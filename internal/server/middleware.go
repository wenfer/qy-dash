package server

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return gw
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	writer      *gzip.Writer
	wroteHeader bool
	shouldGzip  bool
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true

	// If Content-Encoding is already set (e.g. static assets pre-gzipped), SSE stream, binary attachment download, or status is No Content/Not Modified, skip gzip
	if w.Header().Get("Content-Encoding") != "" ||
		strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") ||
		strings.HasPrefix(w.Header().Get("Content-Type"), "application/octet-stream") ||
		strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") ||
		code == http.StatusNoContent ||
		code == http.StatusNotModified {
		w.shouldGzip = false
		w.ResponseWriter.WriteHeader(code)
		return
	}

	w.shouldGzip = true
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Add("Vary", "Accept-Encoding")
	w.Header().Del("Content-Length")
	w.ResponseWriter.WriteHeader(code)
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.shouldGzip {
		return w.writer.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *gzipResponseWriter) Flush() {
	if w.shouldGzip && w.writer != nil {
		_ = w.writer.Flush()
	}
	if fl, ok := w.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (w *gzipResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := w.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, fmt.Errorf("underlying ResponseWriter does not implement http.Hijacker")
}

// Unwrap exposes the underlying ResponseWriter so http.NewResponseController
// (e.g. SetWriteDeadline for long-running SSE / deploy endpoints) works through gzip.
func (w *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (s *Server) extendWriteDeadline(w http.ResponseWriter, d time.Duration) {
	rc := http.NewResponseController(w)
	if d <= 0 {
		_ = rc.SetWriteDeadline(time.Time{})
		return
	}
	_ = rc.SetWriteDeadline(time.Now().Add(d))
}

func (s *Server) gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// HEAD 响应不允许携带响应体
		if r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}

		// Skip if client doesn't support gzip
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}

		// Skip WebSocket connections
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade") {
			next.ServeHTTP(w, r)
			return
		}

		gw := gzipWriterPool.Get().(*gzip.Writer)
		gw.Reset(w)
		gzw := &gzipResponseWriter{
			ResponseWriter: w,
			writer:         gw,
		}
		defer func() {
			if gzw.shouldGzip {
				_ = gw.Close()
			}
			gw.Reset(io.Discard)
			gzipWriterPool.Put(gw)
		}()

		next.ServeHTTP(gzw, r)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) writeError(w http.ResponseWriter, status int, msg string) {
	s.writeJSON(w, status, map[string]string{"error": msg})
}

// 常见弱口令黑名单：命中即视为仍在使用默认/弱密码。
var weakPasswords = map[string]bool{
	"admin123": true, "admin": true, "password": true, "123456": true,
	"admin888": true, "12345678": true, "root": true, "admin@123": true,
}

// isDefaultPassword 判断口令是否为空或属于常见弱口令。
func isDefaultPassword(pass string) bool {
	p := strings.TrimSpace(pass)
	return p == "" || weakPasswords[strings.ToLower(p)]
}

// getServerURL returns the canonical base URL (scheme://host) for the incoming request
func (s *Server) getServerURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	} else if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		peer := peerIP(r)
		trustedProxy := !s.trustedProxies.empty() && s.trustedProxies.isTrusted(peer)
		localReverseProxy := s.trustedProxies.empty() && peer != nil && (peer.IsLoopback() || peer.IsPrivate())
		if trustedProxy || localReverseProxy {
			scheme = "https"
		}
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}

// getClientIP 返回请求的真实客户端 IP。
//
// 委托给 clientIP：只有在 TCP 对端属于显式配置的可信代理网段时，才采信
// CF-Connecting-IP / X-Forwarded-For。详见 proxytrust.go 的策略说明。
func (s *Server) getClientIP(r *http.Request) string {
	return s.clientIP(r)
}
