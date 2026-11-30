package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

//go:embed dist/*
var distFS embed.FS

//go:embed package.json
var packageJSON []byte

// Version returns the version defined in web/package.json
func Version() string {
	var meta struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(packageJSON, &meta); err == nil && meta.Version != "" {
		return meta.Version
	}
	return "dev"
}

type staticFile struct {
	raw         []byte
	gzipped     []byte
	contentType string
	etag        string
	isAsset     bool
}

type staticServer struct {
	files     map[string]*staticFile
	indexFile *staticFile
}

var (
	handlerOnce   sync.Once
	cachedHandler http.Handler
)

func getMimeType(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".webp":
		return "image/webp"
	case ".map":
		return "application/json"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

func gzipBytes(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(data); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Handler returns an optimized http.Handler that serves the embedded React + TypeScript production build
// with in-memory gzip compression, immutable asset caching, and SPA fallback.
func Handler() http.Handler {
	handlerOnce.Do(func() {
		sub, err := fs.Sub(distFS, "dist")
		if err != nil {
			cachedHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte("React production build not found in web/dist"))
			})
			return
		}

		server := &staticServer{
			files: make(map[string]*staticFile),
		}

		_ = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}

			data, err := fs.ReadFile(sub, p)
			if err != nil {
				return nil
			}

			// Pre-compress with gzip
			gzData, _ := gzipBytes(data)

			// Calculate ETag based on sha256
			h := sha256.Sum256(data)
			etag := `"` + hex.EncodeToString(h[:8]) + `"`

			cleanPath := "/" + filepath.ToSlash(p)
			isAsset := strings.HasPrefix(cleanPath, "/assets/")

			sf := &staticFile{
				raw:         data,
				gzipped:     gzData,
				contentType: getMimeType(p),
				etag:        etag,
				isAsset:     isAsset,
			}

			server.files[cleanPath] = sf
			if cleanPath == "/index.html" {
				server.indexFile = sf
			}
			return nil
		})

		cachedHandler = server
	})

	return cachedHandler
}

func (s *staticServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	reqPath := path.Clean(r.URL.Path)

	var target *staticFile
	if reqPath == "/" || reqPath == "." {
		target = s.indexFile
	} else if file, ok := s.files[reqPath]; ok {
		target = file
	} else if strings.Contains(reqPath, "/assets/") {
		// Missing hashed asset (including nested SPA paths) should return 404 rather than fallback to index.html
		http.NotFound(w, r)
		return
	} else {
		// SPA route fallback (e.g. /servers, /dashboard, etc.)
		target = s.indexFile
	}

	if target == nil {
		http.NotFound(w, r)
		return
	}

	// Set Content-Type
	w.Header().Set("Content-Type", target.contentType)

	// Set Caching Headers
	if target.isAsset {
		// Assets with content hash in Vite dist are immutable and can be aggressively cached for 1 year
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		// HTML must revalidate to pick up new hashed assets upon deployment
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
	}

	w.Header().Set("ETag", target.etag)

	// Conditional ETag check
	if match := r.Header.Get("If-None-Match"); match != "" {
		if strings.Contains(match, target.etag) || match == "*" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}

	// Check if client supports Gzip
	serveGzip := false
	if len(target.gzipped) > 0 && len(target.gzipped) < len(target.raw) {
		acceptEncoding := r.Header.Get("Accept-Encoding")
		if strings.Contains(acceptEncoding, "gzip") {
			serveGzip = true
		}
	}

	if serveGzip {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		w.Header().Set("Content-Length", strconv.Itoa(len(target.gzipped)))
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(target.gzipped)
	} else {
		w.Header().Set("Content-Length", strconv.Itoa(len(target.raw)))
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(target.raw)
	}
}
