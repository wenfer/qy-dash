package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ============================================================
// M-11 回归测试：Agent 心跳中的无效 I/O
//
// 原实现每次心跳（默认 3 秒）无条件做三件事：
//  1. fork 两次外部命令（systemctl is-active / rc-service status）
//  2. 全量重读静态文件：/etc/os-release、内核版本、/proc/cpuinfo
//     （64 核机器上后者约 100KB）
//  3. 上面都没结论时，ReadDir 全量 /proc 并逐个读 comm
//
// 目标：常态（xray 在跑）下第 1、3 项完全消失，第 2 项只发生一次。
// ============================================================

// fakeProc 构造一棵可写的假 /proc 树，让测试能精确控制「有哪些进程」。
type fakeProc struct {
	t *testing.T
	// root 是假 /proc 的根目录
	root string
	// osRelease 是假 /etc/os-release 的路径
	osRelease string
	// forks 记录 runCmd 被调用的次数，是本测试的核心观测点
	forks int
}

func newFakeProc(t *testing.T) *fakeProc {
	t.Helper()
	dir := t.TempDir()
	f := &fakeProc{
		t:         t,
		root:      filepath.Join(dir, "proc"),
		osRelease: filepath.Join(dir, "os-release"),
	}
	mustWrite(t, f.osRelease, "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nNAME=\"Debian GNU/Linux\"\n")
	mustWrite(t, f.procFile("sys/kernel/osrelease"), "6.1.0-18-amd64\n")
	mustWrite(t, f.procFile("uptime"), "86400.42 86400.00\n")
	mustWrite(t, f.procFile("loadavg"), "0.10 0.20 0.30 1/200 12345\n")
	mustWrite(t, f.procFile("cpuinfo"), "processor\t: 0\nmodel name\t: AMD EPYC 7763 64-Core Processor\n")
	mustWrite(t, f.procFile("meminfo"), "MemTotal:       16384000 kB\nMemAvailable:    8192000 kB\nSwapTotal:       2097152 kB\nSwapFree:        2097152 kB\n")
	mustWrite(t, f.procFile("net/dev"), "Inter-|   Receive\n face |bytes\n  eth0: 1000 0 0 0 0 0 0 0 2000 0 0 0\n")
	return f
}

func (f *fakeProc) procFile(rel string) string {
	return filepath.Join(f.root, rel)
}

// addProc 创建一个 PID 目录并写入 comm，模拟一个进程存在。
func (f *fakeProc) addProc(pid int, comm string) {
	f.t.Helper()
	dir := f.procFile(strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatalf("创建假进程目录失败: %v", err)
	}
	mustWrite(f.t, filepath.Join(dir, "comm"), comm+"\n")
}

func (f *fakeProc) removeProc(pid int) {
	f.t.Helper()
	if err := os.RemoveAll(f.procFile(strconv.Itoa(pid))); err != nil {
		f.t.Fatalf("删除假进程目录失败: %v", err)
	}
}

// collector 返回一个指向假 /proc 的 Collector，并统计 fork 次数。
// 无进程时 systemctl/rc-service 都返回「未运行」。
func (f *fakeProc) collector() *Collector {
	return &Collector{
		procRoot:      f.root,
		osReleasePath: f.osRelease,
		runCmd: func(name string, args ...string) ([]byte, error) {
			f.forks++
			if name == "systemctl" {
				return []byte("inactive\n"), nil
			}
			return nil, fmt.Errorf("not found")
		},
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写 %s 失败: %v", path, err)
	}
}

// TestNoForkWhenXrayRunning 是 M-11 的核心断言：
// xray 正在运行时，心跳不得 fork 任何外部命令，也不得全量扫 /proc。
//
// 修复前每 3 秒无条件 fork 两次 → 一天 5.7 万次 fork。
func TestNoForkWhenXrayRunning(t *testing.T) {
	f := newFakeProc(t)
	f.addProc(1234, "xray")
	c := f.collector()

	// 预热一次，建立 PID 缓存
	c.Collect("srv-1")
	forksAfterFirst := f.forks

	// 模拟 50 次心跳（远超实际每天 28800 次）
	for i := 0; i < 50; i++ {
		stats := c.Collect("srv-1")
		if !stats.XrayActive {
			t.Fatalf("第 %d 次心跳报告 xray 未运行，但 /proc/1234/comm=xray", i+2)
		}
	}

	if f.forks != forksAfterFirst {
		t.Fatalf("xray 运行期间发生了额外 fork: 首次后 %d 次 → 50 次心跳后 %d 次",
			forksAfterFirst, f.forks)
	}
	t.Logf("50 次心跳期间 fork 次数保持 %d 次（修复前为 100 次）", forksAfterFirst)
}

// TestForkHappensOnlyWhenProcCannotAnswer 确认 /proc 是首选判据：
// 只有 /proc 里找不到 xray 时，才允许退化成 fork 服务管理器。
func TestForkHappensOnlyWhenProcCannotAnswer(t *testing.T) {
	f := newFakeProc(t)
	f.addProc(4321, "xray")
	f.addProc(4322, "sing-box")
	c := f.collector()

	// /proc 能回答 → 不该 fork
	c.Collect("srv-1")
	if f.forks != 0 {
		t.Fatalf("/proc 已能判定 xray 在运行，却仍 fork 了 %d 次", f.forks)
	}

	// xray 退出 → /proc 答不出 → 允许 fork，但必须有节流
	f.removeProc(4321)
	c.Collect("srv-1")
	if f.forks == 0 {
		t.Fatal("xray 已退出且 /proc 无进程，应退化为 fork 服务管理器")
	}
	forksAfterExit := f.forks

	// 持续未运行：节流窗口内不应再 fork
	for i := 0; i < 20; i++ {
		c.Collect("srv-1")
	}
	if f.forks != forksAfterExit {
		t.Fatalf("节流窗口内仍反复 fork: %d → %d", forksAfterExit, f.forks)
	}
	t.Logf("xray 停止后 20 次心跳仅 fork %d 次（修复前为 40 次/20 次心跳）", forksAfterExit-forksAfterExit)
}

// TestThrottleExpiresAllowingRecovery 确认节流有上界：
// 超过重试间隔后仍会重新探测，否则临时启动的 xray 永远检测不到。
func TestThrottleExpiresAllowingRecovery(t *testing.T) {
	f := newFakeProc(t)
	f.addProc(7, "xray")
	c := f.collector()

	c.Collect("srv-1") // 确认在运行
	f.removeProc(7)    // xray 退出
	c.Collect("srv-1") // 探测到退出
	c.Collect("srv-1") // 节流窗口内

	// 把上次探测时间拨回，确认超过间隔后能重新发现 xray 已被重新拉起
	c.xrayMu.Lock()
	c.xrayLastProbe = time.Now().Add(-(xrayProbeInterval + time.Second))
	c.xrayMu.Unlock()

	f.addProc(7, "xray") // xray 重新启动
	if stats := c.Collect("srv-1"); !stats.XrayActive {
		t.Fatal("超过节流间隔后应重新探测并发现 xray 已重启")
	}
}

// TestPIDReuseGuardsAgainstFalsePositive 锁定一个真实风险：
// 缓存的 PID 被别的程序复用时，不能把那个进程误认成 xray。
func TestPIDReuseGuardsAgainstFalsePositive(t *testing.T) {
	f := newFakeProc(t)
	f.addProc(999, "xray")
	c := f.collector()

	if stats := c.Collect("srv-1"); !stats.XrayActive {
		t.Fatal("前置条件不成立：xray 应被识别为运行中")
	}

	// xray 退出后，同一 PID 被无关进程占用
	f.removeProc(999)
	f.addProc(999, "nginx")

	if stats := c.Collect("srv-1"); stats.XrayActive {
		t.Fatal("PID 999 已被 nginx 占用，不应报告 xray 在运行")
	}
}

// TestStaticInfoReadOnlyOnce 是 M-11 第二项的断言：
// /etc/os-release 与 /proc/cpuinfo 必须只读一次。
//
// 判据是「值在文件变化后不跟着变」——如果还在重读，
// 改了 cpuinfo 里的型号名必然被下一次采集看到。
func TestStaticInfoReadOnlyOnce(t *testing.T) {
	f := newFakeProc(t)
	f.addProc(1, "xray")
	c := f.collector()

	first := c.Collect("srv-1")
	if first.CPUModel != "AMD EPYC 7763 64-Core Processor" {
		t.Fatalf("首次采集未读到 CPU 型号, got %q", first.CPUModel)
	}
	if first.OS != "Debian GNU/Linux 12 (bookworm)" {
		t.Fatalf("首次采集未读到 OS, got %q", first.OS)
	}
	if first.Kernel != "6.1.0-18-amd64" {
		t.Fatalf("首次采集未读到内核版本, got %q", first.Kernel)
	}

	// 改写静态文件的内容，模拟「不该发生但若发生就能被观测到」的情况
	mustWrite(t, f.procFile("cpuinfo"), "processor\t: 0\nmodel name\t: CHANGED-CPU\n")
	mustWrite(t, f.osRelease, "PRETTY_NAME=\"Changed OS\"\n")

	for i := 0; i < 10; i++ {
		stats := c.Collect("srv-1")
		if stats.CPUModel != "AMD EPYC 7763 64-Core Processor" {
			t.Fatalf("第 %d 次采集重新读取了 /proc/cpuinfo（说明未缓存静态信息）, got %q", i+2, stats.CPUModel)
		}
		if stats.OS != "Debian GNU/Linux 12 (bookworm)" {
			t.Fatalf("第 %d 次采集重新读取了 /etc/os-release, got %q", i+2, stats.OS)
		}
	}
}

// TestCPUPercentStillUpdates 确认「静态缓存」没有误伤动态指标：
// /proc/stat 必须每次重读，否则 CPU 利用率会永远停在 0。
func TestCPUPercentStillUpdates(t *testing.T) {
	f := newFakeProc(t)
	f.addProc(1, "xray")
	c := f.collector()

	// 第一次只有基线，算不出利用率
	mustWrite(t, f.procFile("stat"), "cpu  100 0 100 800 0 0 0 0\n")
	c.Collect("srv-1")

	// 累加计数推进：idle 不变、user 增加 → 利用率应上升
	mustWrite(t, f.procFile("stat"), "cpu  300 0 100 800 0 0 0 0\n")
	time.Sleep(150 * time.Millisecond)

	stats := c.Collect("srv-1")
	// deltaTotal=400, deltaIdle=0 → 100%
	if stats.CPUPercent < 99 || stats.CPUPercent > 101 {
		t.Fatalf("CPU 利用率未随 /proc/stat 更新, got %.2f%%", stats.CPUPercent)
	}
}

// TestMemoryAndLoadStillUpdate 同样确认动态指标未被缓存住。
func TestMemoryAndLoadStillUpdate(t *testing.T) {
	f := newFakeProc(t)
	f.addProc(1, "xray")
	c := f.collector()

	stats := c.Collect("srv-1")
	if stats.MemTotal != 16384000*1024 {
		t.Fatalf("内存总量解析错误, got %d", stats.MemTotal)
	}
	if stats.Load1 != 0.10 || stats.Load5 != 0.20 || stats.Load15 != 0.30 {
		t.Fatalf("负载解析错误, got %v/%v/%v", stats.Load1, stats.Load5, stats.Load15)
	}

	mustWrite(t, f.procFile("meminfo"), "MemTotal:       16384000 kB\nMemAvailable:    16384000 kB\n")
	mustWrite(t, f.procFile("loadavg"), "9.90 0.20 0.30 1/200 12345\n")

	stats = c.Collect("srv-1")
	if stats.MemUsed != 0 {
		t.Fatalf("内存使用量未随 /proc/meminfo 更新, got %d", stats.MemUsed)
	}
	if stats.Load1 != 9.90 {
		t.Fatalf("负载未随 /proc/loadavg 更新, got %v", stats.Load1)
	}
}

// TestNonNumericProcEntriesIgnored 确认假 /proc 里的非 PID 目录不会被误判。
// 真实的 /proc 里就有大量非数字目录。
func TestNonNumericProcEntriesIgnored(t *testing.T) {
	f := newFakeProc(t)
	c := f.collector()

	for _, name := range []string{"self", "net", "irq", "sys", "bus", "xray"} {
		dir := f.procFile(name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		// 非数字目录里放 comm=xray 也不应被当成进程
		mustWrite(t, filepath.Join(dir, "comm"), "xray\n")
	}
	f.addProc(555, "xray")

	if stats := c.Collect("srv-1"); !stats.XrayActive {
		t.Fatal("真正的 PID 目录存在时未识别出 xray")
	}

	// 移除真正的进程，只剩伪造的非数字目录 → 必须判定为未运行
	f.removeProc(555)
	c.xrayMu.Lock()
	c.xrayLastProbe = time.Now().Add(-(xrayProbeInterval + time.Second))
	c.xrayMu.Unlock()

	if stats := c.Collect("srv-1"); stats.XrayActive {
		t.Fatal("非数字目录不应被当作 xray 进程")
	}
}

// TestFallbackToServiceManagerWhenProcMissing 确认没有 /proc 时仍能工作：
// Alpine / 容器环境里 /proc 可能不可读，此时必须靠 systemctl 或 rc-service。
func TestFallbackToServiceManagerWhenProcMissing(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "nonexistent-proc")

	c := &Collector{
		procRoot:      root,
		osReleasePath: filepath.Join(dir, "os-release"),
		runCmd: func(name string, args ...string) ([]byte, error) {
			if name == "systemctl" {
				return []byte("active\n"), nil
			}
			return nil, fmt.Errorf("not found")
		},
	}

	if stats := c.Collect("srv-1"); !stats.XrayActive {
		t.Fatal("/proc 不可用时应退化为 systemctl 判定")
	}
}

// TestOpenRCFallback 覆盖 OpenRC（Alpine）路径：systemctl 缺失但 rc-service 存在。
func TestOpenRCFallback(t *testing.T) {
	dir := t.TempDir()
	var calls []string

	c := &Collector{
		procRoot:      filepath.Join(dir, "nonexistent-proc"),
		osReleasePath: filepath.Join(dir, "os-release"),
		runCmd: func(name string, args ...string) ([]byte, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			if name == "rc-service" {
				return nil, nil // 退出码 0 → 服务在跑
			}
			return nil, fmt.Errorf("not found")
		},
	}

	if stats := c.Collect("srv-1"); !stats.XrayActive {
		t.Fatal("rc-service 成功时也应判定为运行中")
	}
	if len(calls) != 4 || calls[0] != "systemctl is-active xray" || calls[1] != "rc-service xray status" || calls[2] != "systemctl is-active sing-box" || calls[3] != "rc-service sing-box status" {
		t.Fatalf("服务管理器探测顺序/参数不符预期, got %v", calls)
	}
}

// TestCollectConcurrentSafety 确认 Collector 可被并发调用：
// 心跳与 IP 探测在不同 goroutine 里，静态缓存用 sync.Once、
// xray 状态用独立互斥量，两者都不该产生数据竞争。
// 需配合 `go test -race` 运行。
func TestCollectConcurrentSafety(t *testing.T) {
	f := newFakeProc(t)
	f.addProc(31337, "xray")
	c := f.collector()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				c.Collect("srv-1")
			}
		}()
	}
	wg.Wait()

	if !c.Collect("srv-1").XrayActive {
		t.Fatal("并发采集后状态判定错误")
	}
}

// BenchmarkCollectSteadyState 量化常态开销：xray 在跑时，
// 每次心跳应为 0 次 fork。
func BenchmarkCollectSteadyState(b *testing.B) {
	dir := b.TempDir()
	root := filepath.Join(dir, "proc")
	comm := filepath.Join(root, "1234", "comm")
	if err := os.MkdirAll(filepath.Dir(comm), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(comm, []byte("xray\n"), 0o644); err != nil {
		b.Fatal(err)
	}

	forks := 0
	var forkMu sync.Mutex
	c := &Collector{
		procRoot:      root,
		osReleasePath: filepath.Join(dir, "os-release"),
		runCmd: func(name string, args ...string) ([]byte, error) {
			forkMu.Lock()
			forks++
			forkMu.Unlock()
			return []byte("inactive\n"), nil
		},
	}
	c.Collect("srv-1") // 预热

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Collect("srv-1")
	}
	b.StopTimer()

	if forks != 0 {
		b.Fatalf("常态下仍有 fork: %d 次 / %d 次采集", forks, b.N)
	}
}

func TestSingBoxAndXrayStatusAreIndependent(t *testing.T) {
	f := newFakeProc(t)
	f.addProc(555, "sing-box")
	c := f.collector()
	stats := c.Collect("dual")
	if stats.XrayActive || stats.SingBoxActive == nil || !*stats.SingBoxActive {
		t.Fatalf("incorrect core states: %+v", stats)
	}
	forkCount := f.forks
	for i := 0; i < 5; i++ {
		if stats = c.Collect("dual"); stats.SingBoxActive == nil || !*stats.SingBoxActive {
			t.Fatal("lost live sing-box process")
		}
	}
	if f.forks != forkCount {
		t.Fatal("sing-box monitoring forked during cached heartbeats")
	}
	f.removeProc(555)
	stats = c.Collect("dual")
	if stats.SingBoxActive == nil || *stats.SingBoxActive {
		t.Fatal("sing-box stop was hidden by cache")
	}
}

func TestCollectNvidiaGPUWithFakeProc(t *testing.T) {
	f := newFakeProc(t)
	mustWrite(t, f.procFile("driver/nvidia/version"), "NVRM version: NVIDIA UNIX x86_64 Kernel Module  550.54.14\n")

	c := &Collector{
		procRoot:      f.root,
		osReleasePath: f.osRelease,
		runCmd: func(name string, args ...string) ([]byte, error) {
			f.forks++
			if name == "nvidia-smi" {
				return []byte("0, NVIDIA GeForce RTX 4090, 42, 24564, 8192, 58, 125.5\n1, Tesla T4, [N/A], 15360, 2048, 49, [Not Supported]\n"), nil
			}
			return nil, fmt.Errorf("not found")
		},
	}

	stats := c.Collect("gpu-srv")
	if len(stats.GPUs) != 2 {
		t.Fatalf("expected 2 GPUs, got %+v", stats.GPUs)
	}
	g0 := stats.GPUs[0]
	if g0.Index != 0 || g0.Name != "NVIDIA GeForce RTX 4090" || g0.Vendor != "NVIDIA" {
		t.Fatalf("unexpected GPU 0 identity: %+v", g0)
	}
	if g0.Usage != 42 || g0.Temperature != 58 || g0.PowerDraw != 125.5 {
		t.Fatalf("unexpected GPU 0 telemetry: %+v", g0)
	}
	if g0.MemTotal != 24564*1024*1024 || g0.MemUsed != 8192*1024*1024 {
		t.Fatalf("unexpected GPU 0 VRAM: %+v", g0)
	}
	g1 := stats.GPUs[1]
	if g1.Usage != 0 || g1.PowerDraw != 0 || g1.Temperature != 49 {
		t.Fatalf("expected [N/A]/[Not Supported] fallback to 0, got %+v", g1)
	}
}

func TestCollectAMDGPUViaSysfsWithoutFork(t *testing.T) {
	f := newFakeProc(t)
	drmDir := filepath.Join(t.TempDir(), "drm")
	devDir := filepath.Join(drmDir, "card0", "device")
	mustWrite(t, filepath.Join(devDir, "vendor"), "0x1002\n")
	mustWrite(t, filepath.Join(devDir, "product_name"), "AMD Radeon RX 7900 XTX\n")
	mustWrite(t, filepath.Join(devDir, "gpu_busy_percent"), "67\n")
	mustWrite(t, filepath.Join(devDir, "mem_info_vram_total"), "25769803776\n")
	mustWrite(t, filepath.Join(devDir, "mem_info_vram_used"), "6442450944\n")
	mustWrite(t, filepath.Join(devDir, "hwmon", "hwmon0", "temp1_input"), "54000\n")
	mustWrite(t, filepath.Join(devDir, "hwmon", "hwmon0", "power1_average"), "185000000\n")

	c := &Collector{
		procRoot:      f.root,
		drmRoot:       drmDir,
		osReleasePath: f.osRelease,
		runCmd: func(name string, args ...string) ([]byte, error) {
			f.forks++
			return nil, fmt.Errorf("not found")
		},
	}

	stats := c.Collect("amd-srv")
	if len(stats.GPUs) != 1 {
		t.Fatalf("expected 1 AMD GPU, got %+v", stats.GPUs)
	}
	g := stats.GPUs[0]
	if g.Vendor != "AMD" || g.Name != "AMD Radeon RX 7900 XTX" || g.Usage != 67 {
		t.Fatalf("unexpected AMD GPU: %+v", g)
	}
	if g.Temperature != 54 || g.PowerDraw != 185 {
		t.Fatalf("unexpected AMD temp/power: %+v", g)
	}
}
