package server

import (
	"strings"
	"testing"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/singbox"
	"qy-dash/internal/subscriber"
	"qy-dash/internal/xray"
)

func repairTestServer(t *testing.T) *Server {
	t.Helper()
	crypto, err := config.NewCryptoService("test-secret-32-chars-long-123456", t.TempDir())
	if err != nil {
		t.Fatalf("NewCryptoService: %v", err)
	}
	return &Server{crypto: crypto}
}

func realityTestNode(t *testing.T, s *Server, stalePublicKey string) *model.XrayNode {
	t.Helper()
	kp, err := xray.GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("GenerateRealityKeyPair: %v", err)
	}
	sid, err := xray.GenerateShortID()
	if err != nil {
		t.Fatalf("GenerateShortID: %v", err)
	}
	enc, err := s.crypto.EncryptString(kp.PrivateKey)
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	return &model.XrayNode{
		ID:                  "node-reality",
		Protocol:            model.ProtocolVLESSReality,
		Core:                model.ProxyCoreSingBox,
		ListenPort:          56493,
		UUID:                "a8098c1a-f86e-11da-bd1a-00112444be1e",
		ServerName:          "cdn.jsdelivr.net",
		PublicKey:           stalePublicKey,
		PrivateKeyEncrypted: enc,
		ShortID:             sid,
		Domain:              "us01-nosla.yijie.de",
		ShareLink: xray.BuildRealityShareLink(xray.ShareLinkParams{
			UUID:      "a8098c1a-f86e-11da-bd1a-00112444be1e",
			Host:      "us01-nosla.yijie.de",
			Port:      56493,
			PublicKey: stalePublicKey, // 故意与私钥不匹配，复现线上故障
			ShortID:   "deadbeef",
			SNI:       "cdn.jsdelivr.net",
			NodeName:  "US-REALITY",
		}),
	}
}

// TestRepairRealityRebuildsConsistentIdentity 验证轮换后：私钥可推导公钥、
// 分享链接中的 pbk/sid/sni 与节点记录三处完全一致——这正是 REALITY 握手成功的前提。
func TestRepairRealityRebuildsConsistentIdentity(t *testing.T) {
	s := repairTestServer(t)
	old := realityTestNode(t, s, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	n := cloneXrayNode(old)

	action, err := s.repairNodeCredentials(n, true)
	if err != nil {
		t.Fatalf("repairNodeCredentials: %v", err)
	}
	if action != "rotated" {
		t.Fatalf("期望 rotated，实际 %s", action)
	}

	priv, err := s.crypto.DecryptString(n.PrivateKeyEncrypted)
	if err != nil {
		t.Fatalf("解密新私钥失败: %v", err)
	}
	derived, err := xray.DerivePublicKeyFromPrivate(priv)
	if err != nil {
		t.Fatalf("推导新公钥失败: %v", err)
	}
	if derived != n.PublicKey {
		t.Fatalf("节点记录公钥(%s)与新私钥推导值(%s)不一致", n.PublicKey, derived)
	}
	if n.UUID == old.UUID {
		t.Error("轮换模式下 UUID 应被更新")
	}

	parsed, err := subscriber.ParseURI(n.ShareLink)
	if err != nil {
		t.Fatalf("解析重建后的分享链接失败: %v", err)
	}
	if parsed.Params["pbk"] != derived {
		t.Errorf("订阅 pbk=%s 与私钥推导公钥=%s 不一致", parsed.Params["pbk"], derived)
	}
	if parsed.Params["sid"] != n.ShortID {
		t.Errorf("订阅 sid=%s 与节点 ShortID=%s 不一致", parsed.Params["sid"], n.ShortID)
	}
	if parsed.Params["sni"] != n.ServerName {
		t.Errorf("订阅 sni=%s 与节点 ServerName=%s 不一致", parsed.Params["sni"], n.ServerName)
	}
	if err := validateRealityIdentity(n, priv, parsed.Params); err != nil {
		t.Errorf("重建后的凭据仍被一致性校验拒绝: %v", err)
	}
}

// TestRepairHysteriaRebuildsConsistentSecret 验证核心侧与订阅侧的 base secret 同源。
func TestRepairHysteriaRebuildsConsistentSecret(t *testing.T) {
	s := repairTestServer(t)
	oldPwd, err := singbox.GeneratePassword()
	if err != nil {
		t.Fatalf("GeneratePassword: %v", err)
	}
	enc, err := s.crypto.EncryptString(oldPwd)
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	n := &model.XrayNode{
		ID:                  "node-hy2",
		Protocol:            model.ProtocolHysteria2,
		Core:                model.ProxyCoreSingBox,
		ListenPort:          60142,
		CredentialEncrypted: enc,
		Domain:              "us01-nosla.yijie.de",
		ShareLink: singbox.BuildHysteria2ShareLink(singbox.Hysteria2LinkOptions{
			Password:   oldPwd,
			Host:       "us01-nosla.yijie.de",
			ServerName: "us01-nosla.yijie.de",
			NodeName:   "US-HY2",
			Port:       60142,
		}),
	}

	action, err := s.repairNodeCredentials(n, true)
	if err != nil {
		t.Fatalf("repairNodeCredentials: %v", err)
	}
	if action != "rotated" {
		t.Fatalf("期望 rotated，实际 %s", action)
	}

	base, err := s.hysteriaBaseSecret(n)
	if err != nil {
		t.Fatalf("hysteriaBaseSecret: %v", err)
	}
	if base == oldPwd {
		t.Error("Hysteria2 密码未被轮换")
	}
	parsed, err := subscriber.ParseURI(n.ShareLink)
	if err != nil {
		t.Fatalf("解析重建后的分享链接失败: %v", err)
	}
	if parsed.Params["password"] != base {
		t.Errorf("订阅 password=%s 与核心 base secret=%s 不一致", parsed.Params["password"], base)
	}
	dbPwd, err := s.crypto.DecryptString(n.CredentialEncrypted)
	if err != nil {
		t.Fatalf("解密新密码失败: %v", err)
	}
	if dbPwd != base {
		t.Errorf("数据库密文=%s 与分享链接密码=%s 不一致", dbPwd, base)
	}
}

// TestRepairReissueKeepsCredentials 验证非轮换模式只重建链接，不改变现有 UUID。
func TestRepairReissueKeepsCredentials(t *testing.T) {
	s := repairTestServer(t)
	old := realityTestNode(t, s, "")
	derivedBefore, err := xray.DerivePublicKeyFromPrivate(mustDecrypt(t, s, old.PrivateKeyEncrypted))
	if err != nil {
		t.Fatalf("DerivePublicKeyFromPrivate: %v", err)
	}
	old.PublicKey = derivedBefore
	old.ShareLink = xray.BuildRealityShareLink(xray.ShareLinkParams{
		UUID: old.UUID, Host: old.Domain, Port: old.ListenPort,
		PublicKey: derivedBefore, ShortID: old.ShortID, SNI: old.ServerName, NodeName: "US-REALITY",
	})

	n := cloneXrayNode(old)
	action, err := s.repairNodeCredentials(n, false)
	if err != nil {
		t.Fatalf("repairNodeCredentials: %v", err)
	}
	if action != "reissued" {
		t.Fatalf("期望 reissued，实际 %s", action)
	}
	if n.UUID != old.UUID {
		t.Error("非轮换模式不应改变 UUID")
	}
	if n.PublicKey != derivedBefore {
		t.Error("非轮换模式应保持原公钥")
	}
	if !strings.Contains(n.ShareLink, "pbk="+derivedBefore) && !strings.Contains(n.ShareLink, "pbk%3D"+derivedBefore) {
		t.Errorf("重建链接缺少原公钥: %s", n.ShareLink)
	}
}

func mustDecrypt(t *testing.T, s *Server, data []byte) string {
	t.Helper()
	v, err := s.crypto.DecryptString(data)
	if err != nil {
		t.Fatalf("DecryptString: %v", err)
	}
	return v
}
