package proxycore

import (
	"errors"
	"strings"
	"testing"
)

func TestEnableBBR_Success(t *testing.T) {
	var executedScript string
	runner := func(script string) (string, error) {
		executedScript = script
		return "成功启用 BBR 拥塞控制算法 (fq + bbr)", nil
	}

	var logs []string
	logFunc := func(format string, args ...any) {
		logs = append(logs, format)
	}

	err := EnableBBR(runner, logFunc)
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}

	if !strings.Contains(executedScript, "net.ipv4.tcp_congestion_control = bbr") {
		t.Errorf("script missing bbr config")
	}

	foundLog := false
	for _, l := range logs {
		if strings.Contains(l, "配置 VPS 内核 BBR") {
			foundLog = true
			break
		}
	}
	if !foundLog {
		t.Errorf("expected info log, got %v", logs)
	}
}

func TestEnableBBR_Error(t *testing.T) {
	runner := func(script string) (string, error) {
		return "permission denied", errors.New("exit status 1")
	}

	var logs []string
	logFunc := func(format string, args ...any) {
		logs = append(logs, format)
	}

	err := EnableBBR(runner, logFunc)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
}
