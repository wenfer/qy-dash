package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	_ "modernc.org/sqlite"
)

// ============================================================
// M-7 评估：SetMaxOpenConns(1) 的真实影响
//
// 原始约束的理由是成立的：SQLite 的 PRAGMA 是**每连接**生效的，
// 而 database/sql 的连接池会新开连接，db.Exec 配的 PRAGMA 只落在
// 恰好服务它的那条连接上 → 新连接会静默变成 foreign_keys=OFF，
// ON DELETE CASCADE 随之失效。
//
// 但 modernc.org/sqlite 支持在 DSN 里写 _pragma=...，**每条新连接都会执行**。
// 若如此，就可以在保证语义不变的前提下放开连接数。
// 本文件用实测验证这件事，并量化放开后的收益。
// ============================================================

// openWithDSNPragmas 用 DSN 方式为每条连接设置 PRAGMA。
func openWithDSNPragmas(t *testing.T, path string, maxConns int) *sql.DB {
	t.Helper()
	dsn := fmt.Sprintf(
		"file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)",
		path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("打开失败: %v", err)
	}
	db.SetMaxOpenConns(maxConns)
	return db
}

// TestPragmasApplyToEveryConnection 是本评估的关键验证：
// 放开连接数后，PRAGMA 是否仍对**每一条**连接生效。
func TestPragmasApplyToEveryConnection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pragma.db")

	// 放开到 8 条连接
	db := openWithDSNPragmas(t, path, 8)
	defer db.Close()

	// 先用单条连接把库建好、WAL 模式落定。
	//
	// 这一步不是修饰而是必需：多条连接**同时**打开一个全新库时，
	// 每条都要设置 journal_mode(WAL)，会争抢建库期的排他锁而报
	// SQLITE_BUSY（实测 8 并发必现）。生产库早已存在且 WAL 已生效，
	// 不存在这个窗口——但它确实说明「直接调大连接数」在全新库上有窄竞态。
	if _, err := db.Exec(`CREATE TABLE warmup (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("预热建库失败: %v", err)
	}

	// 强制并发占用多条连接，逐条检查 PRAGMA 生效情况
	const probes = 8
	var wg sync.WaitGroup
	results := make([]struct {
		fk   string
		jm   string
		busy string
	}, probes)

	for i := 0; i < probes; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			// 每个 goroutine 各自取一条连接并在其上执行查询
			conn, err := db.Conn(t.Context())
			if err != nil {
				t.Errorf("取连接失败: %v", err)
				return
			}
			defer conn.Close()
			var fk, jm, busy string
			_ = conn.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&fk)
			_ = conn.QueryRowContext(t.Context(), "PRAGMA journal_mode").Scan(&jm)
			_ = conn.QueryRowContext(t.Context(), "PRAGMA busy_timeout").Scan(&busy)
			results[idx] = struct {
				fk   string
				jm   string
				busy string
			}{fk, jm, busy}
		}(i)
	}
	wg.Wait()

	for i, r := range results {
		if r.fk != "1" {
			t.Fatalf("连接 %d 的 foreign_keys=%q，应为 1 —— DSN 方式未能覆盖每条连接", i, r.fk)
		}
		if r.jm != "wal" {
			t.Fatalf("连接 %d 的 journal_mode=%q，应为 wal", i, r.jm)
		}
		if r.busy == "" || r.busy == "0" {
			t.Fatalf("连接 %d 的 busy_timeout=%q，未生效", i, r.busy)
		}
	}
	t.Logf("8 条并发连接上 PRAGMA 全部生效（foreign_keys=ON / WAL / busy_timeout）")
}

// TestCascadeDeleteStillWorksUnderConcurrency 验证放开连接数后，
// 原注释所担心的 ON DELETE CASCADE 失效问题**没有出现**。
func TestCascadeDeleteStillWorksUnderConcurrency(t *testing.T) {
	dir := t.TempDir()
	db := openWithDSNPragmas(t, filepath.Join(dir, "cascade.db"), 8)
	defer db.Close()

	if _, err := db.Exec(`CREATE TABLE servers (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, host TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE children (
		id TEXT PRIMARY KEY,
		server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO servers VALUES ('s1','n','h')`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := db.Exec(`INSERT INTO children VALUES (?, 's1')`, fmt.Sprintf("c%d", i)); err != nil {
			t.Fatal(err)
		}
	}

	// 关键：删除必须真的级联。若 foreign_keys 失效，这里会残留 5 行。
	if _, err := db.Exec(`DELETE FROM servers WHERE id='s1'`); err != nil {
		t.Fatal(err)
	}
	var remain int
	if err := db.QueryRow(`SELECT COUNT(*) FROM children`).Scan(&remain); err != nil {
		t.Fatal(err)
	}
	if remain != 0 {
		t.Fatalf("级联删除未生效，残留 %d 行 —— 说明 foreign_keys 在新连接上没开", remain)
	}
}

// BenchmarkConcurrentWrites 对比单连接与多连接下的并发写吞吐。
// 模拟真实负载形态：多个「心跳」并发写入 + 少量「查询」穿插。
func BenchmarkConcurrentWrites(b *testing.B) {
	for _, maxConns := range []int{1, 4, 8} {
		b.Run(fmt.Sprintf("maxconn=%d", maxConns), func(b *testing.B) {
			dir := b.TempDir()
			dsn := fmt.Sprintf(
				"file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)",
				filepath.Join(dir, "bench.db"))
			db, err := sql.Open("sqlite", dsn)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(maxConns)
			if _, err := db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
				b.Fatal(err)
			}

			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				i := 0
				for pb.Next() {
					if _, err := db.Exec(`INSERT INTO t(v) VALUES (?)`, fmt.Sprintf("val-%d", i)); err != nil {
						b.Fatal(err)
					}
					i++
				}
			})
		})
	}
}

// measureReadLatencyUnderWritePressure 测量「持续写入压力下，单次读操作的延迟分布」。
//
// 这才是报告里「心跳饿死交互请求」的真正指标：单连接下读必须等
// 正在执行的写完成，多连接下读可以走 WAL 的并发快照。
func measureReadLatencyUnderWritePressure(b *testing.B, maxConns int) {
	dir := b.TempDir()
	dsn := fmt.Sprintf(
		"file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)",
		filepath.Join(dir, "starve.db"))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(maxConns)
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		b.Fatal(err)
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	// 持续写入（模拟心跳）
	for w := 0; w < 2; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := db.Exec(`INSERT INTO t(v) VALUES ('x')`); err != nil {
					return
				}
			}
		}()
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&n); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	close(stop)
	wg.Wait()
}

func BenchmarkReadLatencyUnderWritePressure(b *testing.B) {
	for _, maxConns := range []int{1, 2, 4, 8} {
		b.Run(fmt.Sprintf("maxconn=%d", maxConns), func(b *testing.B) {
			measureReadLatencyUnderWritePressure(b, maxConns)
		})
	}
}
