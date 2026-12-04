package netutil

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDefaultIPGuardBlocksPrivateAndMetadata(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:8080/health",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/",
		"http://172.16.0.5/",
		"http://192.168.1.1/",
		"http://100.64.0.1/",
		"http://[::1]:8080/",
		"file:///etc/passwd",
	}
	for _, raw := range blocked {
		if err := ValidateHTTPURL(context.Background(), raw, nil); err == nil {
			t.Fatalf("expected SSRF block for %s, got nil", raw)
		}
	}
}

func TestSafeHTTPClientBlocksRedirectToLoopback(t *testing.T) {
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("secret"))
	}))
	defer targetSrv.Close()

	client := NewSafeHTTPClient(3*time.Second, nil)
	if _, err := client.Get(targetSrv.URL); err == nil {
		t.Fatalf("expected SafeHTTPClient to block direct loopback request")
	}

	req, _ := http.NewRequest(http.MethodGet, targetSrv.URL, nil)
	viaReq, _ := http.NewRequest(http.MethodGet, "https://public.example.com/start", nil)
	viaReq.Header.Set("Authorization", "Bearer top-secret")
	if err := client.CheckRedirect(req, []*http.Request{viaReq}); err == nil {
		t.Fatalf("expected SafeHTTPClient CheckRedirect to reject redirect to loopback")
	}
}
