package xray

import (
	"strings"
	"testing"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
)

// ============================================================
// M-4 部署回滚回归测试
//
// 修复前：handleDeploy 先同步 DNS 再部署，部署在第 4/5/6 步失败时
// Cloudflare 记录已指向该 VPS，而上面没有服务监听 → 死节点，且无任何回滚。
// deployer 内部同样会留下半成品（config.json 被覆盖、防火墙端口已放行）。
//
// 修复分两处：
//  1. server.handleDeploy：DNS 改为部署成功后再同步（根治）
//  2. xray.Deployer：覆盖 config.json 前备份，启动失败时恢复并重启
// ============================================================

// deployTestOptions 构造一份最小可用的部署参数（走 Agent 通道，不碰真实 SSH）。
func deployTestOptions(t *testing.T, runner func(string) (string, error)) DeployOptions {
	t.Helper()
	srv := &model.Server{
		ID: "srv-1", Name: "测试节点", Host: "10.0.0.1", SSHPort: 22,
		SSHUser: "root", AuthType: model.AuthTypeAgent,
		NetworkType: model.NetworkTypeDualStack, Status: model.ServerStatusOnline,
	}
	// Deploy 在第 5 步会用 CryptoService 加密私钥，必须给真实实例
	// （生产环境 server.go 传入的恒为非 nil）
	crypto, err := config.NewCryptoService("rollback-test-secret", t.TempDir())
	if err != nil {
		t.Fatalf("创建加密服务失败: %v", err)
	}

	return DeployOptions{
		Server:        srv,
		Port:          443,
		AgentRunner:   runner,
		CryptoService: crypto,
		LogFunc:       func(string) {},
	}
}

// TestDeployBacksUpConfigBeforeOverwrite 确认覆盖配置前先备份。
func TestDeployBacksUpConfigBeforeOverwrite(t *testing.T) {
	var sawBackup bool
	runner := func(script string) (string, error) {
		if strings.Contains(script, "config.json.qy-bak") &&
			strings.Contains(script, "cp -p") &&
			strings.Contains(script, "cat << 'EOF' > /usr/local/etc/xray/config.json") {
			// 备份语句必须出现在覆盖语句**之前**
			sawBackup = strings.Index(script, "config.json.qy-bak") <
				strings.Index(script, "cat << 'EOF' > /usr/local/etc/xray/config.json")
		}
		// 后续步骤一律「成功」，让流程走到最后
		return "active\n", nil
	}

	d := NewDeployOrchestrator()
	_, _ = d.Deploy(t.Context(), deployTestOptions(t, runner))
	if !sawBackup {
		t.Fatal("未在覆盖 config.json 之前执行备份")
	}
}

// TestDeployRollsBackOnStartFailure 确认服务启动失败时执行回滚。
func TestDeployRollsBackOnStartFailure(t *testing.T) {
	var rollbackScript string
	runner := func(script string) (string, error) {
		if strings.Contains(script, "ROLLBACK_RESTORED") || strings.Contains(script, "ROLLBACK_NO_BACKUP") {
			rollbackScript = script
			return "ROLLBACK_RESTORED\n", nil
		}
		// 状态检查一律返回 inactive，触发启动失败分支
		if strings.Contains(script, "is-active") || strings.Contains(script, "pgrep -x xray") {
			return "inactive\n", nil
		}
		return "", nil
	}

	d := NewDeployOrchestrator()
	res, err := d.Deploy(t.Context(), deployTestOptions(t, runner))
	if err == nil {
		t.Fatal("服务未启动时部署应失败")
	}
	if res != nil {
		t.Fatal("失败时不应返回部署结果")
	}
	if rollbackScript == "" {
		t.Fatal("启动失败后未执行回滚脚本")
	}
	// 回滚必须恢复备份并重启服务
	for _, want := range []string{
		"config.json.qy-bak", // 找到备份
		"cp -p",              // 恢复
		"systemctl restart",  // 重启
		"rc-service",         // OpenRC 分支
	} {
		if !strings.Contains(rollbackScript, want) {
			t.Fatalf("回滚脚本缺少 %q:\n%s", want, rollbackScript)
		}
	}
}

// TestDeploySucceedsWithoutRollback 确认成功路径不会触发回滚。
func TestDeploySucceedsWithoutRollback(t *testing.T) {
	var rollbackCalled bool
	runner := func(script string) (string, error) {
		if strings.Contains(script, "ROLLBACK_RESTORED") || strings.Contains(script, "ROLLBACK_NO_BACKUP") {
			rollbackCalled = true
			return "ROLLBACK_RESTORED\n", nil
		}
		return "active\n", nil
	}

	d := NewDeployOrchestrator()
	_, err := d.Deploy(t.Context(), deployTestOptions(t, runner))
	if err != nil {
		t.Logf("部署返回错误（fake runner 下可能因其他步骤失败）: %v", err)
	}
	if rollbackCalled {
		t.Fatal("部署成功时不应执行回滚")
	}
}

// TestDeployNodeNameWithCountryPrefix 验证部署 Xray 节点时会自动根据国家代码拼接前缀。
func TestDeployNodeNameWithCountryPrefix(t *testing.T) {
	runner := func(script string) (string, error) {
		return "active\n", nil
	}

	opts := deployTestOptions(t, runner)
	opts.Server.Name = "dedirock"
	opts.Server.CountryCode = "US"

	d := NewDeployOrchestrator()
	res, err := d.Deploy(t.Context(), opts)
	if err != nil {
		t.Fatalf("部署失败: %v", err)
	}

	if !strings.HasSuffix(res.ShareLink, "#US-dedirock") {
		t.Fatalf("生成的 ShareLink 未按国家拼接前缀: %s, 期望以 #US-dedirock 结尾", res.ShareLink)
	}
}
