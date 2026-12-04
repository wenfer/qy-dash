package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
)

const (
	nqPollInterval     = 2 * time.Second
	nqMaxRunDuration   = 15 * time.Minute
	nqMaxPollFailures  = 6
	nqMaxOutputPersist = 512 * 1024
)

var (
	nqJobIDPattern     = regexp.MustCompile(`^[a-f0-9]{12,32}$`)
	nqReportURLPattern = regexp.MustCompile(`(?i)https?://(?:www\.)?nodequality\.com/r/[A-Za-z0-9_-]+`)
	nqAnsiPattern      = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)
)

type nqSSEEvent struct {
	Event string
	Data  any
}

type nqActiveJob struct {
	id          string
	serverID    string
	serverName  string
	mu          sync.Mutex
	record      model.NQTestResult
	outputBuf   strings.Builder
	cancelled   bool
	finished    bool
	doneCh      chan struct{}
	cancelFunc  context.CancelFunc
	subscribers map[chan nqSSEEvent]struct{}
}

func newNQJobID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%016x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func isValidNQJobID(id string) bool {
	return nqJobIDPattern.MatchString(id)
}

func (j *nqActiveJob) subscribe() (snapshot model.NQTestResult, currentOutput string, ch chan nqSSEEvent, finished bool) {
	ch = make(chan nqSSEEvent, 64)
	j.mu.Lock()
	defer j.mu.Unlock()
	snapshot = j.record
	currentOutput = j.outputBuf.String()
	finished = j.finished
	if !finished {
		if j.subscribers == nil {
			j.subscribers = make(map[chan nqSSEEvent]struct{})
		}
		j.subscribers[ch] = struct{}{}
	}
	return snapshot, currentOutput, ch, finished
}

func (j *nqActiveJob) unsubscribe(ch chan nqSSEEvent) {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.subscribers, ch)
}

func (j *nqActiveJob) broadcast(ev nqSSEEvent) {
	j.mu.Lock()
	subs := make([]chan nqSSEEvent, 0, len(j.subscribers))
	for ch := range j.subscribers {
		subs = append(subs, ch)
	}
	j.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func stripNQANSI(s string) string {
	clean := nqAnsiPattern.ReplaceAllString(s, "")
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")
	return clean
}

func extractNQReportURL(s string) string {
	matches := nqReportURLPattern.FindAllString(stripNQANSI(s), -1)
	if len(matches) == 0 {
		return ""
	}
	return matches[len(matches)-1]
}

func detectNQStage(output string) string {
	clean := stripNQANSI(output)
	stageMarkers := []struct {
		stage    string
		keywords []string
	}{
		{"报告已生成", []string{"nodequality.com/r/"}},
		{"清理沙箱环境", []string{"安装后清理", "Clean Up after Installation"}},
		{"回程路由追踪", []string{"正在运行回程路由追踪", "Running Backroute Trace"}},
		{"网络质量测试", []string{"正在运行网络质量测试", "Running Network Quality Test"}},
		{"IP 质量测试", []string{"正在运行 IP 质量测试", "Running IP Quality Test"}},
		{"硬件质量测试", []string{"正在运行硬件质量测试", "Running Hardware Quality Test"}},
		{"采集基础硬件信息", []string{"硬件信息", "Hardware Info"}},
		{"加载 BenchOS 无痕沙箱", []string{"加载 BenchOs", "Load BenchOs"}},
		{"准备沙箱环境", []string{"安装前清理", "Clean Up before Installation"}},
	}

	bestIdx := -1
	bestStage := ""
	for _, sm := range stageMarkers {
		for _, kw := range sm.keywords {
			if idx := strings.LastIndex(clean, kw); idx > bestIdx {
				bestIdx = idx
				bestStage = sm.stage
			}
		}
	}
	return bestStage
}

func evaluateNQOutcome(output string, cancelled bool) (status, reportURL, errMsg string) {
	clean := stripNQANSI(output)
	reportURL = extractNQReportURL(clean)
	if cancelled {
		return "cancelled", reportURL, "用户已取消测试"
	}
	for _, line := range strings.Split(clean, "\n") {
		if idx := strings.Index(line, "__QY_NQ_ERR__:"); idx >= 0 {
			msg := strings.TrimSpace(line[idx+len("__QY_NQ_ERR__:"):])
			if msg == "" {
				msg = "NodeQuality 启动失败"
			}
			return "failed", "", msg
		}
	}
	if reportURL != "" {
		return "completed", reportURL, ""
	}
	if strings.Contains(clean, "No space left on device") {
		return "failed", "", "目标主机磁盘或临时目录空间不足（No space left on device），请释放至少 1.5 GB 可用空间后重试"
	}
	// NodeQuality.sh post_cleanup ends with `exit 1` even on normal completion.
	if strings.Contains(clean, "安装后清理") || strings.Contains(clean, "Clean Up after Installation") {
		return "completed", "", ""
	}
	return "failed", "", "NodeQuality 测试异常中断，未生成完整报告"
}

func buildNQLaunchScript(jobID string, opts model.NQTestOptions) (string, error) {
	if !isValidNQJobID(jobID) {
		return "", fmt.Errorf("非法的任务 ID")
	}
	if err := opts.Validate(); err != nil {
		return "", err
	}

	var flags []string
	switch opts.IPVersion {
	case "4":
		flags = append(flags, "-4")
	case "6":
		flags = append(flags, "-6")
	}
	if opts.Language == "en" {
		flags = append(flags, "-E")
	}
	flagStr := strings.Join(flags, " ")
	workDir := "/tmp/qy-nq-" + jobID

	script := fmt.Sprintf(`set -e
WORKDIR="%s"
rm -rf "$WORKDIR"
mkdir -p "$WORKDIR"
: > "$WORKDIR/output.log"
: > "$WORKDIR/status"

cat << 'QY_NQ_RUNNER' > "$WORKDIR/run.sh"
#!/bin/sh
WORKDIR="%s"
LOG="$WORKDIR/output.log"
exec >>"$LOG" 2>&1

if ! command -v bash >/dev/null 2>&1; then
  echo "__QY_NQ_ERR__:目标主机缺少 bash，无法运行 NodeQuality 脚本"
  echo "DONE:1" > "$WORKDIR/status"
  exit 1
fi
if ! command -v curl >/dev/null 2>&1; then
  echo "__QY_NQ_ERR__:目标主机缺少 curl，无法下载 NodeQuality 脚本"
  echo "DONE:1" > "$WORKDIR/status"
  exit 1
fi

SB_DIR=""
SB_AVAIL=0
SB_KIND=""
for cand in /var/tmp /root /var/cache /opt /home /tmp; do
  [ -d "$cand" ] && [ -w "$cand" ] || continue
  FSTYPE=""
  AVAIL=0
  LINE=$(df -PTk "$cand" 2>/dev/null | awk 'NR==2 {print $2, $5}')
  if [ -n "$LINE" ]; then
    FSTYPE=${LINE%%%% *}
    AVAIL=${LINE##* }
  else
    AVAIL=$(df -Pk "$cand" 2>/dev/null | awk 'NR==2 {print $4}')
    if command -v stat >/dev/null 2>&1; then
      FSTYPE=$(stat -f -c '%%T' "$cand" 2>/dev/null || true)
    fi
  fi
  case "$AVAIL" in
    ''|*[!0-9]*) AVAIL=0 ;;
  esac
  IS_DISK=1
  case "$FSTYPE" in
    tmpfs|ramfs|devtmpfs) IS_DISK=0 ;;
  esac
  if [ "$IS_DISK" -eq 1 ]; then
    if [ "$SB_KIND" != "disk" ] || [ "$AVAIL" -gt "$SB_AVAIL" ]; then
      SB_DIR="$cand"
      SB_AVAIL="$AVAIL"
      SB_KIND="disk"
    fi
  elif [ -z "$SB_DIR" ] || { [ "$SB_KIND" != "disk" ] && [ "$AVAIL" -gt "$SB_AVAIL" ]; }; then
    SB_DIR="$cand"
    SB_AVAIL="$AVAIL"
    SB_KIND="${FSTYPE:-tmpfs}"
  fi
done
[ -n "$SB_DIR" ] || SB_DIR="/tmp"
SANDBOX_BASE="${SB_DIR%%/}/qy-nq-sb-%s"
if ! mkdir -p "$SANDBOX_BASE" 2>/dev/null; then
  SANDBOX_BASE="$WORKDIR/sb"
  mkdir -p "$SANDBOX_BASE"
fi
echo "$SANDBOX_BASE" > "$WORKDIR/sandbox_dir"
export TMPDIR="$SANDBOX_BASE"
SB_AVAIL_MB=$((SB_AVAIL / 1024))
echo "[QY-DASH] 沙箱目录: $SANDBOX_BASE (类型: ${SB_KIND:-unknown}, 可用空间: ${SB_AVAIL_MB} MB)"

cd "$WORKDIR" || exit 1
echo "[QY-DASH] 正在拉取 NodeQuality 官方脚本..."
if ! curl -fsSL --connect-timeout 15 --max-time 60 "https://run.NodeQuality.com" -o "$WORKDIR/nq.sh"; then
  echo "[QY-DASH] 主地址拉取失败，尝试 GitHub Raw 备用地址..."
  if ! curl -fsSL --connect-timeout 15 --max-time 60 "https://raw.githubusercontent.com/LloydAsp/NodeQuality/refs/heads/main/NodeQuality.sh" -o "$WORKDIR/nq.sh"; then
    echo "__QY_NQ_ERR__:无法下载 NodeQuality 脚本，请检查节点网络连通性"
    echo "DONE:1" > "$WORKDIR/status"
    exit 1
  fi
fi

printf '%%s\n%%s\n%%s\n%%s\n' '%s' '%s' '%s' '%s' > "$WORKDIR/answers.txt"
chmod +x "$WORKDIR/nq.sh"

set +e
bash "$WORKDIR/nq.sh" -d "$SANDBOX_BASE" %s < "$WORKDIR/answers.txt"
RC=$?
if [ -n "$SANDBOX_BASE" ] && ! mount 2>/dev/null | grep -Fq "$SANDBOX_BASE"; then
  rm -rf "$SANDBOX_BASE" >/dev/null 2>&1 || true
fi
echo "DONE:$RC" > "$WORKDIR/status"
QY_NQ_RUNNER

chmod 700 "$WORKDIR/run.sh"
nohup sh "$WORKDIR/run.sh" </dev/null >/dev/null 2>&1 &
PID=$!
echo "$PID" > "$WORKDIR/pid"
echo "STARTED:$PID"
`, workDir, workDir, jobID, opts.HardwareMode, opts.IPQualityMode, opts.NetQualityMode, opts.BackrouteMode, flagStr)

	return script, nil
}

func buildNQPollScript(jobID string, offset int64) string {
	workDir := "/tmp/qy-nq-" + jobID
	startByte := offset + 1
	return fmt.Sprintf(`WORKDIR="%s"
LOG="$WORKDIR/output.log"
SIZE=0
if [ -f "$LOG" ]; then
  SIZE=$(wc -c < "$LOG" 2>/dev/null | tr -d ' ' || echo 0)
fi
ALIVE=0
if [ -f "$WORKDIR/pid" ]; then
  PID=$(cat "$WORKDIR/pid" 2>/dev/null || true)
  if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
    ALIVE=1
  fi
fi
STATUS=$(cat "$WORKDIR/status" 2>/dev/null || true)
echo "===SIZE:${SIZE}==="
echo "===ALIVE:${ALIVE}==="
echo "===STATUS:${STATUS}==="
echo "===CHUNK==="
if [ -f "$LOG" ] && [ "${SIZE:-0}" -gt "%d" ]; then
  tail -c +%d "$LOG" 2>/dev/null | head -c 65536 || true
fi
`, workDir, offset, startByte)
}

func buildNQCancelScript(jobID string) string {
	workDir := "/tmp/qy-nq-" + jobID
	return fmt.Sprintf(`WORKDIR="%s"
if [ -f "$WORKDIR/pid" ]; then
  PID=$(cat "$WORKDIR/pid" 2>/dev/null || true)
  if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
    if command -v pkill >/dev/null 2>&1; then
      pkill -TERM -P "$PID" >/dev/null 2>&1 || true
    fi
    kill -TERM "$PID" >/dev/null 2>&1 || true
    sleep 2
  fi
fi
`, workDir)
}

func buildNQCleanupScript(jobID string) string {
	workDir := "/tmp/qy-nq-" + jobID
	return fmt.Sprintf(`WORKDIR="%s"
if [ -f "$WORKDIR/sandbox_dir" ]; then
  SBDIR=$(cat "$WORKDIR/sandbox_dir" 2>/dev/null || true)
  if [ -n "$SBDIR" ] && [ "$SBDIR" != "/" ] && ! mount 2>/dev/null | grep -Fq "$SBDIR"; then
    rm -rf "$SBDIR" >/dev/null 2>&1 || true
  fi
fi
if ! mount 2>/dev/null | grep -Fq "$WORKDIR"; then
  rm -rf "$WORKDIR" >/dev/null 2>&1 || true
fi
`, workDir)
}

func parseNQPollOutput(raw string) (size int64, alive bool, statusLine string, chunk string) {
	lines := strings.SplitN(raw, "===CHUNK===\n", 2)
	header := lines[0]
	if len(lines) == 2 {
		chunk = lines[1]
	} else {
		// Handle edge case where ===CHUNK=== sits at very end without trailing newline
		if idx := strings.Index(raw, "===CHUNK==="); idx >= 0 {
			header = raw[:idx]
			rest := strings.TrimPrefix(raw[idx+len("===CHUNK==="):], "\n")
			chunk = rest
		}
	}
	for _, line := range strings.Split(header, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "===SIZE:") && strings.HasSuffix(line, "==="):
			val := strings.TrimSuffix(strings.TrimPrefix(line, "===SIZE:"), "===")
			if n, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil {
				size = n
			}
		case strings.HasPrefix(line, "===ALIVE:") && strings.HasSuffix(line, "==="):
			val := strings.TrimSuffix(strings.TrimPrefix(line, "===ALIVE:"), "===")
			alive = strings.TrimSpace(val) == "1"
		case strings.HasPrefix(line, "===STATUS:") && strings.HasSuffix(line, "==="):
			statusLine = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "===STATUS:"), "==="))
		}
	}
	return size, alive, statusLine, chunk
}

// runShortCommand runs a short control/poll command through the node's Agent or configured mock runner.
func (s *Server) runShortNodeCommand(ctx context.Context, srv *model.Server, script string) (string, error) {
	if srv == nil {
		return "", fmt.Errorf("目标服务器不存在")
	}
	if s.runnerProvider != nil {
		runner, _, err := s.runnerProvider(ctx, srv)
		if err != nil {
			return "", err
		}
		if runner != nil {
			return runner(script)
		}
	}
	if s.agentHub == nil || !s.agentHub.IsAgentOnline(srv.ID) {
		return "", fmt.Errorf("目标主机 Agent 处于离线状态，无法执行 NodeQuality 测评")
	}
	return s.agentHub.ExecScript(ctx, srv.ID, script)
}

// handleServerNQTest handles GET / POST / DELETE /api/v1/servers/:id/nq-test.
func (s *Server) handleServerNQTest(w http.ResponseWriter, r *http.Request, serverID string) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	switch r.Method {
	case http.MethodGet:
		wantsStream := r.URL.Query().Get("stream") == "1" || strings.Contains(r.Header.Get("Accept"), "text/event-stream")
		if wantsStream {
			if val, ok := s.nqJobs.Load(serverID); ok {
				s.streamNQJobSSE(w, r, val.(*nqActiveJob))
				return
			}
			s.writeError(w, http.StatusNotFound, "当前没有正在运行的 NodeQuality 任务")
			return
		}

		var (
			running bool
			current *model.NQTestResult
			latest  *model.NQTestResult
			history []*model.NQTestResult
		)
		if val, ok := s.nqJobs.Load(serverID); ok {
			job := val.(*nqActiveJob)
			job.mu.Lock()
			snap := job.record
			snap.RawOutput = job.outputBuf.String()
			running = !job.finished
			job.mu.Unlock()
			current = &snap
			latest = &snap
		}
		if s.nqRepo != nil {
			if list, err := s.nqRepo.ListByServerID(serverID, 10); err == nil {
				history = list
				if latest == nil && len(list) > 0 {
					latest = list[0]
				}
			}
		}
		if history == nil {
			history = []*model.NQTestResult{}
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"running": running,
			"current": current,
			"latest":  latest,
			"history": history,
		})

	case http.MethodPost:
		opts := model.DefaultNQTestOptions()
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
			var parsed model.NQTestOptions
			if decErr := json.NewDecoder(r.Body).Decode(&parsed); decErr != nil && decErr != io.EOF {
				s.writeError(w, http.StatusBadRequest, "解析 NQ 测试参数失败: "+decErr.Error())
				return
			} else if decErr == nil {
				opts = parsed
			}
		}
		if err := opts.Validate(); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		if existingVal, loaded := s.nqJobs.Load(serverID); loaded {
			existing := existingVal.(*nqActiveJob)
			existing.mu.Lock()
			stillRunning := !existing.finished
			existing.mu.Unlock()
			if stillRunning {
				s.writeError(w, http.StatusConflict, "该主机已有 NodeQuality 测试正在运行中")
				return
			}
		}

		if s.runnerProvider == nil && (s.agentHub == nil || !s.agentHub.IsAgentOnline(srv.ID)) {
			s.writeError(w, http.StatusBadRequest, "目标主机 Agent 处于离线状态，无法启动 NodeQuality 测评")
			return
		}

		jobID := newNQJobID()
		launchScript, err := buildNQLaunchScript(jobID, opts)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		launchCtx, launchCancel := context.WithTimeout(r.Context(), 20*time.Second)
		launchOut, launchErr := s.runShortNodeCommand(launchCtx, srv, launchScript)
		launchCancel()
		if launchErr != nil {
			s.writeError(w, http.StatusBadGateway, "启动 NodeQuality 后台任务失败: "+launchErr.Error())
			return
		}
		if !strings.Contains(launchOut, "STARTED:") {
			s.writeError(w, http.StatusBadGateway, "目标主机未能成功拉起 NodeQuality 进程: "+strings.TrimSpace(launchOut))
			return
		}

		now := time.Now().UTC()
		rec := model.NQTestResult{
			ID:         jobID,
			ServerID:   srv.ID,
			ServerName: srv.Name,
			Status:     "running",
			Stage:      "正在启动测评脚本",
			Options:    opts,
			StartedAt:  now,
		}
		if s.nqRepo != nil {
			_ = s.nqRepo.Create(&rec)
		}

		bgCtx, bgCancel := context.WithTimeout(context.Background(), nqMaxRunDuration)
		job := &nqActiveJob{
			id:         jobID,
			serverID:   srv.ID,
			serverName: srv.Name,
			record:     rec,
			doneCh:     make(chan struct{}),
			cancelFunc: bgCancel,
		}
		s.nqJobs.Store(srv.ID, job)
		go s.monitorNQJob(bgCtx, srv, job)

		wantsStream := r.URL.Query().Get("stream") == "1" || strings.Contains(r.Header.Get("Accept"), "text/event-stream")
		if wantsStream {
			s.streamNQJobSSE(w, r, job)
			return
		}
		s.writeJSON(w, http.StatusAccepted, rec)

	case http.MethodDelete:
		val, ok := s.nqJobs.Load(serverID)
		if !ok {
			s.writeError(w, http.StatusNotFound, "当前没有正在运行的 NodeQuality 任务")
			return
		}
		job := val.(*nqActiveJob)
		job.mu.Lock()
		job.cancelled = true
		job.record.Stage = "正在取消并清理 BenchOS 挂载"
		job.mu.Unlock()

		job.broadcast(nqSSEEvent{Event: "stage", Data: map[string]string{"stage": "正在取消并清理 BenchOS 挂载"}})

		cancelCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_, _ = s.runShortNodeCommand(cancelCtx, srv, buildNQCancelScript(job.id))
		cancel()

		if job.cancelFunc != nil {
			job.cancelFunc()
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"status": "cancelling", "id": job.id})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) monitorNQJob(ctx context.Context, srv *model.Server, job *nqActiveJob) {
	defer close(job.doneCh)
	defer func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, _ = s.runShortNodeCommand(cleanCtx, srv, buildNQCleanupScript(job.id))
		cleanCancel()
		if job.cancelFunc != nil {
			job.cancelFunc()
		}
		s.nqJobs.Delete(job.serverID)
	}()

	var offset int64
	pollFailures := 0
	lastPersist := time.Now()
	pollInterval := nqPollInterval
	if s.runnerProvider != nil {
		pollInterval = 30 * time.Millisecond
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	finishJob := func(status, reportURL, errMsg, stage string) {
		now := time.Now().UTC()
		job.mu.Lock()
		job.finished = true
		job.record.Status = status
		if reportURL != "" {
			job.record.ReportURL = reportURL
		}
		job.record.Error = errMsg
		if stage != "" {
			job.record.Stage = stage
		}
		job.record.FinishedAt = &now
		job.record.DurationMs = now.Sub(job.record.StartedAt).Milliseconds()
		job.record.RawOutput = job.outputBuf.String()
		finalCopy := job.record
		job.mu.Unlock()

		if s.nqRepo != nil {
			_ = s.nqRepo.Update(&finalCopy)
			_ = s.nqRepo.PruneOldByServerID(job.serverID, 10)
		}
		job.broadcast(nqSSEEvent{Event: "done", Data: finalCopy})
	}

	for {
		select {
		case <-ctx.Done():
			job.mu.Lock()
			wasCancelled := job.cancelled
			fullOut := job.outputBuf.String()
			job.mu.Unlock()

			if wasCancelled {
				finishJob("cancelled", extractNQReportURL(fullOut), "用户已取消测试", "已取消")
			} else {
				finishJob("failed", extractNQReportURL(fullOut), "NodeQuality 测评超时（超过 15 分钟）", "测评超时")
			}
			return

		case <-ticker.C:
			pollCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
			raw, err := s.runShortNodeCommand(pollCtx, srv, buildNQPollScript(job.id, offset))
			cancel()

			if err != nil {
				pollFailures++
				if pollFailures >= nqMaxPollFailures {
					job.mu.Lock()
					fullOut := job.outputBuf.String()
					wasCancelled := job.cancelled
					job.mu.Unlock()
					if wasCancelled {
						finishJob("cancelled", extractNQReportURL(fullOut), "用户已取消测试", "已取消")
					} else {
						finishJob("failed", extractNQReportURL(fullOut), "连续失联导致测评中断: "+err.Error(), "连接中断")
					}
					return
				}
				continue
			}
			pollFailures = 0

			size, alive, statusLine, chunk := parseNQPollOutput(raw)
			if chunk != "" {
				offset += int64(len(chunk))
				cleanChunk := stripNQANSI(chunk)

				job.mu.Lock()
				job.outputBuf.WriteString(cleanChunk)
				fullOut := job.outputBuf.String()
				newStage := detectNQStage(fullOut)
				stageChanged := newStage != "" && newStage != job.record.Stage
				if stageChanged {
					job.record.Stage = newStage
				}
				foundURL := extractNQReportURL(fullOut)
				urlChanged := foundURL != "" && foundURL != job.record.ReportURL
				if urlChanged {
					job.record.ReportURL = foundURL
				}
				job.mu.Unlock()

				if cleanChunk != "" {
					job.broadcast(nqSSEEvent{Event: "output", Data: map[string]string{"chunk": cleanChunk}})
				}
				if stageChanged {
					job.broadcast(nqSSEEvent{Event: "stage", Data: map[string]string{"stage": newStage}})
				}
				if urlChanged {
					job.broadcast(nqSSEEvent{Event: "report_url", Data: map[string]string{"report_url": foundURL}})
				}
			}

			// Catch up offset if file size jumped beyond 64KB chunk
			if size > offset {
				continue
			}

			if strings.HasPrefix(statusLine, "DONE:") || (!alive && statusLine != "") {
				job.mu.Lock()
				wasCancelled := job.cancelled
				fullOut := job.outputBuf.String()
				job.mu.Unlock()

				finalStatus, finalURL, finalErr := evaluateNQOutcome(fullOut, wasCancelled)
				finalStage := "测评完成"
				if finalStatus == "failed" {
					finalStage = "测评失败"
				} else if finalStatus == "cancelled" {
					finalStage = "已取消"
				}
				finishJob(finalStatus, finalURL, finalErr, finalStage)
				return
			}

			if time.Since(lastPersist) >= 15*time.Second && s.nqRepo != nil {
				job.mu.Lock()
				snap := job.record
				snap.RawOutput = job.outputBuf.String()
				job.mu.Unlock()
				_ = s.nqRepo.Update(&snap)
				lastPersist = time.Now()
			}
		}
	}
}

func (s *Server) streamNQJobSSE(w http.ResponseWriter, r *http.Request, job *nqActiveJob) {
	s.extendWriteDeadline(w, nqMaxRunDuration+time.Minute)

	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeEvent := func(event string, data any) error {
		payload, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, payload); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}

	snap, initialOut, ch, alreadyFinished := job.subscribe()
	defer job.unsubscribe(ch)

	// Send initial snapshot + buffered logs so reopening the modal seamlessly catches up
	_ = writeEvent("meta", snap)
	if initialOut != "" {
		_ = writeEvent("output", map[string]string{"chunk": initialOut})
	}
	if alreadyFinished {
		_ = writeEvent("done", snap)
		return
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-job.doneCh:
			// Drain remaining queued events before ending stream
			for {
				select {
				case ev := <-ch:
					_ = writeEvent(ev.Event, ev.Data)
					if ev.Event == "done" {
						return
					}
				default:
					job.mu.Lock()
					finalSnap := job.record
					finalSnap.RawOutput = job.outputBuf.String()
					job.mu.Unlock()
					_ = writeEvent("done", finalSnap)
					return
				}
			}
		case ev := <-ch:
			if err := writeEvent(ev.Event, ev.Data); err != nil {
				return
			}
			if ev.Event == "done" {
				return
			}
		case <-keepalive.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}
