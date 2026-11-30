package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	h := Handler()

	t.Run("Root Index.html", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("expected text/html, got %s", rec.Header().Get("Content-Type"))
		}
		if !strings.Contains(rec.Header().Get("Cache-Control"), "no-cache") {
			t.Fatalf("expected no-cache, got %s", rec.Header().Get("Cache-Control"))
		}
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("expected gzip content-encoding, got %s", rec.Header().Get("Content-Encoding"))
		}

		gz, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatalf("failed to decompress: %v", err)
		}
		defer gz.Close()
		body, err := io.ReadAll(gz)
		if err != nil {
			t.Fatalf("failed to read decompressed body: %v", err)
		}
		if !strings.Contains(string(body), "<div id=\"root\">") {
			t.Fatalf("expected root div in html body, got %s", string(body))
		}
		if strings.Contains(string(body), "\"./assets/") {
			t.Fatalf("expected root-relative /assets/ paths in index.html, got relative ./assets/ in %s", string(body))
		}
	})

	t.Run("Hashed Asset Cache-Control", func(t *testing.T) {
		// Look for an existing asset in server
		s, ok := h.(*staticServer)
		if !ok {
			t.Skip("not staticServer")
		}
		var assetPath string
		for p := range s.files {
			if strings.HasPrefix(p, "/assets/") && strings.HasSuffix(p, ".js") {
				assetPath = p
				break
			}
		}
		if assetPath == "" {
			t.Skip("no asset found in dist")
		}

		req := httptest.NewRequest(http.MethodGet, assetPath, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("expected immutable cache-control, got %s", rec.Header().Get("Cache-Control"))
		}
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("expected gzip content-encoding, got %s", rec.Header().Get("Content-Encoding"))
		}
	})

	t.Run("SPA Fallback Route", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/dashboard/servers/node-1", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("expected text/html, got %s", rec.Header().Get("Content-Type"))
		}
	})

	t.Run("Missing Asset 404", func(t *testing.T) {
		for _, p := range []string{"/assets/not-exists.js", "/terminal/share/assets/not-exists.js"} {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Fatalf("expected 404 for %s, got %d", p, rec.Code)
			}
		}
	})

	t.Run("Shared Terminal SPA Route", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/terminal/share/0123456789abcdef", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("expected text/html, got %s", rec.Header().Get("Content-Type"))
		}
	})
}
