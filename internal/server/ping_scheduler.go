package server

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

// PingScheduler periodically dispatches enabled PingTasks to online agents and persists results.
type PingScheduler struct {
	pingRepo   *store.PingRepository
	serverRepo *store.ServerRepository
	agentHub   *AgentHub

	mu          sync.Mutex
	lastRunAt   map[string]time.Time
	lastPruneAt time.Time
	onPingLoss  func(serverID, taskID, taskName string, lossPct float64)
	stopChan    chan struct{}
}

func (p *PingScheduler) SetPingLossHook(fn func(serverID, taskID, taskName string, lossPct float64)) {
	p.mu.Lock()
	p.onPingLoss = fn
	p.mu.Unlock()
}

func NewPingScheduler(pingRepo *store.PingRepository, serverRepo *store.ServerRepository, hub *AgentHub) *PingScheduler {
	return &PingScheduler{
		pingRepo:   pingRepo,
		serverRepo: serverRepo,
		agentHub:   hub,
		lastRunAt:  make(map[string]time.Time),
		stopChan:   make(chan struct{}),
	}
}

func (p *PingScheduler) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-p.stopChan:
				return
			case <-ticker.C:
				p.tick()
			}
		}
	}()
}

func (p *PingScheduler) Stop() {
	select {
	case <-p.stopChan:
	default:
		close(p.stopChan)
	}
}

func (p *PingScheduler) tick() {
	if p.pingRepo == nil || p.agentHub == nil {
		return
	}
	tasks, err := p.pingRepo.ListTasks()
	if err != nil || len(tasks) == 0 {
		return
	}

	now := time.Now()
	p.mu.Lock()
	var dueTasks []*model.PingTask
	for _, t := range tasks {
		if !t.Enabled {
			continue
		}
		interval := time.Duration(t.IntervalSec) * time.Second
		if interval < 10*time.Second {
			interval = 60 * time.Second
		}
		if last, ok := p.lastRunAt[t.ID]; !ok || now.Sub(last) >= interval {
			dueTasks = append(dueTasks, t)
			p.lastRunAt[t.ID] = now
		}
	}
	shouldPrune := p.lastPruneAt.IsZero() || now.Sub(p.lastPruneAt) >= 6*time.Hour
	if shouldPrune {
		p.lastPruneAt = now
	}
	p.mu.Unlock()

	if shouldPrune {
		_ = p.pingRepo.PruneRecordsOlderThan(now.Add(-31 * 24 * time.Hour).Unix())
	}

	if len(dueTasks) == 0 {
		return
	}

	p.dispatchTasks(dueTasks)
}

func (p *PingScheduler) dispatchTasks(tasks []*model.PingTask) {
	servers, err := p.serverRepo.List()
	if err != nil {
		return
	}

	perAgent := make(map[string][]model.PingTaskDispatchItem)
	for _, t := range tasks {
		targetSet := make(map[string]bool, len(t.ServerIDs))
		for _, id := range t.ServerIDs {
			targetSet[id] = true
		}
		for _, srv := range servers {
			if srv.StealthReport {
				continue
			}
			if len(targetSet) > 0 && !targetSet[srv.ID] {
				continue
			}
			if p.agentHub.IsAgentOnline(srv.ID) {
				perAgent[srv.ID] = append(perAgent[srv.ID], model.PingTaskDispatchItem{
					TaskID:    t.ID,
					Type:      t.Type,
					Target:    t.Target,
					TimeoutMs: t.TimeoutMs,
				})
			}
		}
	}

	multiAgent := len(perAgent) > 1
	for clientID, items := range perAgent {
		agent := p.agentHub.GetAgent(clientID)
		if agent == nil || len(items) == 0 {
			continue
		}
		payload, err := json.Marshal(model.PingTaskDispatchBatch{Tasks: items})
		if err != nil {
			continue
		}
		if multiAgent {
			var b [8]byte
			jitterMs := 0
			if _, rErr := rand.Read(b[:]); rErr == nil {
				jitterMs = int(binary.LittleEndian.Uint64(b[:]) % 2500)
			}
			go func(target *AgentControlClient, data []byte, delayMs int) {
				if delayMs > 0 {
					time.Sleep(time.Duration(delayMs) * time.Millisecond)
				}
				_ = target.SendFrame(model.FramePingTask, 0, data)
			}(agent, payload, jitterMs)
		} else {
			_ = agent.SendFrame(model.FramePingTask, 0, payload)
		}
	}
}

func (p *PingScheduler) HandleAgentResults(serverID string, payload []byte) {
	if p.pingRepo == nil || serverID == "" {
		return
	}
	var batch model.PingTaskResultBatch
	if err := json.Unmarshal(payload, &batch); err != nil || len(batch.Results) == 0 {
		return
	}
	now := time.Now().Unix()
	records := make([]model.PingRecord, 0, len(batch.Results))
	for _, r := range batch.Results {
		ts := r.Timestamp
		if ts <= 0 {
			ts = now
		}
		records = append(records, model.PingRecord{
			TaskID:    r.TaskID,
			ServerID:  serverID,
			Timestamp: ts,
			LatencyMs: r.LatencyMs,
			Success:   r.Success,
		})
	}
	_ = p.pingRepo.InsertRecords(records)

	p.mu.Lock()
	hook := p.onPingLoss
	p.mu.Unlock()
	if hook != nil {
		failedTasks := make(map[string]struct{})
		for _, r := range records {
			if !r.Success && r.TaskID != "" {
				failedTasks[r.TaskID] = struct{}{}
			}
		}
		for taskID := range failedTasks {
			total, failed, err := p.pingRepo.RecentLossStats(taskID, serverID, now-600)
			if err != nil || total < 3 || failed <= 0 {
				continue
			}
			lossPct := float64(failed) / float64(total) * 100.0
			taskName := taskID
			if t, err := p.pingRepo.GetTask(taskID); err == nil && t != nil && t.Name != "" {
				taskName = t.Name
			}
			hook(serverID, taskID, taskName, lossPct)
		}
	}
}

// GET /api/v1/servers/:id/metrics?range=1h|24h|7d|30d
func (s *Server) handleServerMetricsHistory(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.metricsRepo == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"samples": []any{}})
		return
	}
	rangeStr := r.URL.Query().Get("range")
	if rangeStr == "" {
		rangeStr = "1h"
	}
	samples, err := s.metricsRepo.QueryHistory(serverID, rangeStr, time.Now())
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"server_id": serverID,
		"range":     rangeStr,
		"samples":   samples,
	})
}

// GET /api/v1/servers/:id/ping-records?range=1h|24h|7d|30d
func (s *Server) handleServerPingRecords(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.pingRepo == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"summaries": []any{}})
		return
	}
	rangeStr := r.URL.Query().Get("range")
	if rangeStr == "" {
		rangeStr = "1h"
	}
	summaries, err := s.pingRepo.QueryServerSummaries(serverID, rangeStr, time.Now())
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"server_id": serverID,
		"range":     rangeStr,
		"summaries": summaries,
	})
}

// GET & POST /api/v1/ping-tasks
func (s *Server) handlePingTasks(w http.ResponseWriter, r *http.Request) {
	if s.pingRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "Ping 存储未初始化")
		return
	}
	switch r.Method {
	case http.MethodGet:
		tasks, err := s.pingRepo.ListTasks()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, tasks)

	case http.MethodPost:
		var req model.PingTask
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析任务参数失败: "+err.Error())
			return
		}
		if err := normalizeAndValidatePingTask(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.pingRepo.CreateTask(&req); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if req.Enabled && s.pingScheduler != nil {
			go s.pingScheduler.dispatchTasks([]*model.PingTask{&req})
		}
		s.writeJSON(w, http.StatusCreated, req)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// /api/v1/ping-tasks/:id and /api/v1/ping-tasks/:id/records|run
func (s *Server) handlePingTaskByID(w http.ResponseWriter, r *http.Request) {
	if s.pingRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "Ping 存储未初始化")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/ping-tasks/")
	parts := strings.Split(path, "/")
	taskID := parts[0]
	if taskID == "" {
		s.writeError(w, http.StatusBadRequest, "Missing task ID")
		return
	}

	task, err := s.pingRepo.GetTask(taskID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if task == nil {
		s.writeError(w, http.StatusNotFound, "Ping 任务不存在")
		return
	}

	if len(parts) >= 2 && parts[1] == "records" {
		if r.Method != http.MethodGet {
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		rangeStr := r.URL.Query().Get("range")
		if rangeStr == "" {
			rangeStr = "1h"
		}
		serverID := r.URL.Query().Get("server_id")
		sum, err := s.pingRepo.QueryRecords(task, serverID, rangeStr, time.Now())
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, sum)
		return
	}

	if len(parts) >= 2 && parts[1] == "run" {
		if r.Method != http.MethodPost {
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		if s.pingScheduler != nil {
			go s.pingScheduler.dispatchTasks([]*model.PingTask{task})
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"status": "dispatched"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		s.writeJSON(w, http.StatusOK, task)
	case http.MethodPut:
		var req model.PingTask
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析参数失败")
			return
		}
		if err := normalizeAndValidatePingTask(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		task.Name = req.Name
		task.Target = req.Target
		task.Type = req.Type
		task.IntervalSec = req.IntervalSec
		task.TimeoutMs = req.TimeoutMs
		task.ServerIDs = req.ServerIDs
		task.Enabled = req.Enabled
		if err := s.pingRepo.UpdateTask(task); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, task)
	case http.MethodDelete:
		if err := s.pingRepo.DeleteTask(taskID); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func normalizeAndValidatePingTask(task *model.PingTask) error {
	task.Name = strings.TrimSpace(task.Name)
	task.Target = strings.TrimSpace(task.Target)
	if task.Name == "" || task.Target == "" {
		return fmt.Errorf("任务名称和探测目标不能为空")
	}
	if task.Type != model.PingTaskICMP && task.Type != model.PingTaskTCP && task.Type != model.PingTaskHTTP {
		task.Type = model.PingTaskTCP
	}
	if task.Type == model.PingTaskHTTP {
		lower := strings.ToLower(task.Target)
		if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
			return fmt.Errorf("HTTP(S) Ping 目标必须以 http:// 或 https:// 开头")
		}
	}
	if task.IntervalSec <= 0 {
		task.IntervalSec = 60
	} else if task.IntervalSec < 10 {
		task.IntervalSec = 10
	} else if task.IntervalSec > 86400 {
		task.IntervalSec = 86400
	}
	if task.TimeoutMs <= 0 {
		task.TimeoutMs = 3000
	} else if task.TimeoutMs < 500 {
		task.TimeoutMs = 500
	} else if task.TimeoutMs > 30000 {
		task.TimeoutMs = 30000
	}
	return nil
}
