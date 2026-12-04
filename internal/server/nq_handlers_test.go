package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"qy-dash/internal/model"
)

func TestNQTestOptionsValidation(t *testing.T) {
	def := model.DefaultNQTestOptions()
	if err := def.Validate(); err != nil {
		t.Fatalf("default NQ options should be valid, got: %v", err)
	}

	fast := model.NQTestOptions{
		HardwareMode:   "f",
		IPQualityMode:  "y",
		NetQualityMode: "l",
		BackrouteMode:  "n",
		IPVersion:      "4",
		Language:       "en",
	}
	if err := fast.Validate(); err != nil {
		t.Fatalf("fast NQ preset should be valid, got: %v", err)
	}

	badCases := []model.NQTestOptions{
		{HardwareMode: "x", IPQualityMode: "y", NetQualityMode: "y", BackrouteMode: "y"},
		{HardwareMode: "y", IPQualityMode: "maybe", NetQualityMode: "y", BackrouteMode: "y"},
		{HardwareMode: "y", IPQualityMode: "y", NetQualityMode: "fast", BackrouteMode: "y"},
		{HardwareMode: "y", IPQualityMode: "y", NetQualityMode: "y", BackrouteMode: "invalid"},
		{HardwareMode: "y", IPQualityMode: "y", NetQualityMode: "y", BackrouteMode: "y", IPVersion: "5"},
		{HardwareMode: "y", IPQualityMode: "y", NetQualityMode: "y", BackrouteMode: "y", Language: "jp"},
		{HardwareMode: "n", IPQualityMode: "n", NetQualityMode: "n", BackrouteMode: "n"},
	}
	for i, tc := range badCases {
		if err := tc.Validate(); err == nil {
			t.Fatalf("case %d (%+v) should fail validation", i, tc)
		}
	}
}

func TestNQScriptBuilderAndParsers(t *testing.T) {
	if _, err := buildNQLaunchScript("bad-id;rm -rf /", model.DefaultNQTestOptions()); err == nil {
		t.Fatalf("expected invalid jobID to be rejected")
	}

	opts := model.NQTestOptions{
		HardwareMode:   "f",
		IPQualityMode:  "y",
		NetQualityMode: "l",
		BackrouteMode:  "n",
		IPVersion:      "4",
		Language:       "en",
	}
	script, err := buildNQLaunchScript("0123456789abcdef", opts)
	if err != nil {
		t.Fatalf("buildNQLaunchScript failed: %v", err)
	}
	for _, want := range []string{
		"https://run.NodeQuality.com",
		"https://raw.githubusercontent.com/LloydAsp/NodeQuality/refs/heads/main/NodeQuality.sh",
		"printf '%s\\n%s\\n%s\\n%s\\n' 'f' 'y' 'l' 'n'",
		"-d \"$SANDBOX_BASE\" -4 -E",
		"/tmp/qy-nq-0123456789abcdef",
		"/var/tmp /root /var/cache /opt /home /tmp",
		"tmpfs|ramfs|devtmpfs",
		"$WORKDIR/sandbox_dir",
		"mount 2>/dev/null | grep -Fq \"$SANDBOX_BASE\"",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("launch script missing %q", want)
		}
	}
	if strings.Contains(script, "%!") {
		t.Fatalf("launch script contains unexpanded fmt.Sprintf marker: %s", script)
	}

	cleanupScript := buildNQCleanupScript("0123456789abcdef")
	for _, want := range []string{
		"$WORKDIR/sandbox_dir",
		"mount 2>/dev/null | grep -Fq \"$SBDIR\"",
		"mount 2>/dev/null | grep -Fq \"$WORKDIR\"",
	} {
		if !strings.Contains(cleanupScript, want) {
			t.Fatalf("cleanup script missing %q", want)
		}
	}

	// Validate POSIX shell syntax of outer launch, inner runner, and cleanup scripts.
	const markerStart = "cat << 'QY_NQ_RUNNER' > \"$WORKDIR/run.sh\"\n"
	const markerEnd = "\nQY_NQ_RUNNER\n"
	startIdx := strings.Index(script, markerStart)
	endIdx := strings.Index(script, markerEnd)
	if startIdx < 0 || endIdx <= startIdx {
		t.Fatalf("failed to extract inner run.sh payload")
	}
	innerRunner := script[startIdx+len(markerStart) : endIdx]
	for name, shBody := range map[string]string{
		"launch":  script,
		"runner":  innerRunner,
		"cleanup": cleanupScript,
	} {
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(shBody)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s script failed sh -n check: %v\n%s", name, err, string(out))
		}
	}

	// Verify ANSI stripping, stage detection, report extraction, and exit-1 tolerance
	sampleLog := "\x1b[1;32m安装前清理\x1b[0m\n" +
		"\x1b[1;32m加载 BenchOs\x1b[0m\n" +
		"\x1b[1;32m正在运行硬件质量测试...\x1b[0m\n" +
		"\x1b[1;32m正在运行网络质量测试...\x1b[0m\n" +
		"Report link: https://nodequality.com/r/AbCdEf12345\n" +
		"\x1b[1;32m安装后清理\x1b[0m\n"

	if got := detectNQStage(sampleLog); got != "清理沙箱环境" {
		t.Fatalf("unexpected stage: %q", got)
	}
	if got := extractNQReportURL(sampleLog); got != "https://nodequality.com/r/AbCdEf12345" {
		t.Fatalf("unexpected report url: %q", got)
	}
	status, url, errMsg := evaluateNQOutcome(sampleLog, false)
	if status != "completed" || url != "https://nodequality.com/r/AbCdEf12345" || errMsg != "" {
		t.Fatalf("expected completed with report URL, got status=%q url=%q err=%q", status, url, errMsg)
	}

	// Failure marker should still surface clean error
	errStatus, _, errDetail := evaluateNQOutcome("__QY_NQ_ERR__:无法下载 NodeQuality 脚本", false)
	if errStatus != "failed" || !strings.Contains(errDetail, "无法下载") {
		t.Fatalf("expected failed outcome, got %q / %q", errStatus, errDetail)
	}

	// No space left on device must override post-cleanup exit-1 fallback even if no report URL exists.
	noSpaceLog := "加载 BenchOs\ntar: BenchOs/usr/lib/python3.11/ftplib.py: Cannot write: No space left on device\n清理中，请稍后。\n安装后清理\n"
	nsStatus, nsURL, nsErr := evaluateNQOutcome(noSpaceLog, false)
	if nsStatus != "failed" || nsURL != "" || !strings.Contains(nsErr, "No space left on device") {
		t.Fatalf("expected failed no-space outcome, got status=%q url=%q err=%q", nsStatus, nsURL, nsErr)
	}
}

func TestNQHandlersEndToEndStreamHistoryAndCancel(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	testSrv := &model.Server{
		ID:          "srv-nq-1",
		Name:        "SG-Benchmark",
		Host:        "203.0.113.88",
		NetworkType: model.NetworkTypeDualStack,
		Status:      model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(testSrv); err != nil {
		t.Fatal(err)
	}

	var (
		pollCount int
		mu        sync.Mutex
	)
	chunks := []string{
		"安装前清理\n加载 BenchOs\n",
		"正在运行硬件质量测试...\n正在运行 IP 质量测试...\n",
		"正在运行网络质量测试...\n报告地址: https://nodequality.com/r/TestReport99\n安装后清理\n",
	}

	srv.runnerProvider = func(ctx context.Context, s *model.Server) (func(string) (string, error), string, error) {
		return func(script string) (string, error) {
			if strings.Contains(script, "nohup sh") {
				return "STARTED:43210\n", nil
			}
			if strings.Contains(script, "===CHUNK===") {
				mu.Lock()
				defer mu.Unlock()
				idx := pollCount
				pollCount++
				if idx < len(chunks) {
					c := chunks[idx]
					alive := 1
					statusLine := ""
					if idx == len(chunks)-1 {
						alive = 0
						// NodeQuality.sh always exits 1 inside post_cleanup
						statusLine = "DONE:1"
					}
					var total int
					for i := 0; i <= idx; i++ {
						total += len(chunks[i])
					}
					return fmt.Sprintf("===SIZE:%d===\n===ALIVE:%d===\n===STATUS:%s===\n===CHUNK===\n%s", total, alive, statusLine, c), nil
				}
				return "===SIZE:100===\n===ALIVE:0===\n===STATUS:DONE:1===\n===CHUNK===\n", nil
			}
			return "", nil
		}, "", nil
	}

	tok := srv.GenerateAuthToken("admin", time.Hour)

	// 1. Start streamed NQ run
	reqBody, _ := json.Marshal(model.DefaultNQTestOptions())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/servers/srv-nq-1/nq-test?stream=1", bytes.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 SSE response, got %d: %s", rec.Code, rec.Body.String())
	}
	sseText := rec.Body.String()
	for _, want := range []string{"event: meta", "event: stage", "event: report_url", "https://nodequality.com/r/TestReport99", "event: done"} {
		if !strings.Contains(sseText, want) {
			t.Fatalf("expected %q in SSE output, got:\n%s", want, sseText)
		}
	}

	// 2. Verify history persisted in SQLite via GET
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/servers/srv-nq-1/nq-test", nil)
	getReq.Header.Set("Authorization", "Bearer "+tok)
	getRec := httptest.NewRecorder()
	srv.Router().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET nq-test failed: %d", getRec.Code)
	}
	var statusResp struct {
		Running bool                  `json:"running"`
		Latest  *model.NQTestResult   `json:"latest"`
		History []*model.NQTestResult `json:"history"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &statusResp); err != nil {
		t.Fatal(err)
	}
	if statusResp.Running {
		t.Fatalf("expected job to be finished")
	}
	if statusResp.Latest == nil || statusResp.Latest.Status != "completed" || statusResp.Latest.ReportURL != "https://nodequality.com/r/TestReport99" {
		t.Fatalf("unexpected persisted latest NQ record: %+v", statusResp.Latest)
	}
	if len(statusResp.History) != 1 {
		t.Fatalf("expected 1 persisted history record, got %d", len(statusResp.History))
	}
}

func TestNQConcurrentConflictAndCancel(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	testSrv := &model.Server{
		ID:          "srv-nq-cancel",
		Name:        "JP-Cancel",
		Host:        "203.0.113.99",
		NetworkType: model.NetworkTypeDualStack,
		Status:      model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(testSrv); err != nil {
		t.Fatal(err)
	}

	var cancelCalled bool
	var mu sync.Mutex
	srv.runnerProvider = func(ctx context.Context, s *model.Server) (func(string) (string, error), string, error) {
		return func(script string) (string, error) {
			if strings.Contains(script, "nohup sh") {
				return "STARTED:9988\n", nil
			}
			if strings.Contains(script, "kill -TERM") {
				mu.Lock()
				cancelCalled = true
				mu.Unlock()
				return "", nil
			}
			if strings.Contains(script, "===CHUNK===") {
				return "===SIZE:0===\n===ALIVE:1===\n===STATUS:===\n===CHUNK===\n", nil
			}
			return "", nil
		}, "", nil
	}

	tok := srv.GenerateAuthToken("admin", time.Hour)

	// Start async job (202 Accepted)
	startReq := httptest.NewRequest(http.MethodPost, "/api/v1/servers/srv-nq-cancel/nq-test", bytes.NewReader([]byte("{}")))
	startReq.Header.Set("Authorization", "Bearer "+tok)
	startRec := httptest.NewRecorder()
	srv.Router().ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d: %s", startRec.Code, startRec.Body.String())
	}

	// Second concurrent start must fail with 409 Conflict
	dupReq := httptest.NewRequest(http.MethodPost, "/api/v1/servers/srv-nq-cancel/nq-test", bytes.NewReader([]byte("{}")))
	dupReq.Header.Set("Authorization", "Bearer "+tok)
	dupRec := httptest.NewRecorder()
	srv.Router().ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for concurrent NQ run, got %d", dupRec.Code)
	}

	// Cancel running job
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/servers/srv-nq-cancel/nq-test", nil)
	delReq.Header.Set("Authorization", "Bearer "+tok)
	delRec := httptest.NewRecorder()
	srv.Router().ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on cancel, got %d", delRec.Code)
	}

	// Wait briefly for monitor goroutine to finalize
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, exists := srv.nqJobs.Load("srv-nq-cancel"); !exists {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	mu.Lock()
	called := cancelCalled
	mu.Unlock()
	if !called {
		t.Fatalf("expected SIGTERM cancel script to be sent to target host")
	}

	latest, err := srv.nqRepo.GetLatestByServerID("srv-nq-cancel")
	if err != nil || latest == nil || latest.Status != "cancelled" {
		t.Fatalf("expected latest persisted status=cancelled, got %+v (err=%v)", latest, err)
	}
}
