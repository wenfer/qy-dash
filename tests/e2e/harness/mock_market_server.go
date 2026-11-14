package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// MarketRelease defines a downloadable release in the marketplace index.
type MarketRelease struct {
	Version     string `json:"version"`
	TargetOS    string `json:"target_os"`
	TargetArch  string `json:"target_arch"`
	DownloadURL string `json:"download_url"`
	SHA256      string `json:"sha256"`
	PublishedAt string `json:"published_at"`
}

// MarketPluginItem defines a plugin entry in index.json.
type MarketPluginItem struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Version        string          `json:"version"`
	Description    string          `json:"description"`
	Author         string          `json:"author,omitempty"`
	Tags           []string        `json:"tags,omitempty"`
	MinHostVersion string          `json:"min_host_version,omitempty"`
	Releases       []MarketRelease `json:"releases"`
}

// MarketCatalog defines index.json structure.
type MarketCatalog struct {
	Version   int                `json:"version"`
	UpdatedAt string             `json:"updated_at"`
	Plugins   []MarketPluginItem `json:"plugins"`
}

// MockMarketServer provides mock HTTP endpoints for marketplace catalog and release downloads.
type MockMarketServer struct {
	Server *httptest.Server
	URL    string

	mu             sync.RWMutex
	catalog        MarketCatalog
	rawCatalogJSON []byte            // if set, served instead of marshaling catalog
	releaseFiles   map[string][]byte // URL path -> zip bytes
	mirrorFailCode int               // if non-zero, mirror endpoint returns this HTTP status
	delayDownload  time.Duration
	abortMidway    int // if > 0, aborts connection after sending abortMidway bytes
}

// NewMockMarketServer initializes an HTTP test server.
func NewMockMarketServer(t *testing.T) *MockMarketServer {
	t.Helper()

	m := &MockMarketServer{
		catalog: MarketCatalog{
			Version:   1,
			UpdatedAt: time.Now().UTC().Format(time.RFC3339),
			Plugins:   make([]MarketPluginItem, 0),
		},
		releaseFiles: make(map[string][]byte),
	}

	mux := http.NewServeMux()

	// 1. Marketplace catalog
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		m.mu.RLock()
		defer m.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		if len(m.rawCatalogJSON) > 0 {
			_, _ = w.Write(m.rawCatalogJSON)
			return
		}
		_ = json.NewEncoder(w).Encode(m.catalog)
	})

	// 2. Direct Release download
	mux.HandleFunc("/releases/", func(w http.ResponseWriter, r *http.Request) {
		m.mu.RLock()
		delay := m.delayDownload
		abortBytes := m.abortMidway
		data, ok := m.releaseFiles[r.URL.Path]
		m.mu.RUnlock()

		if delay > 0 {
			time.Sleep(delay)
		}
		if !ok {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))

		if abortBytes > 0 && abortBytes < len(data) {
			_, _ = w.Write(data[:abortBytes])
			// Force abort connection via panic with http.ErrAbortHandler or closing underlying hijack
			if hj, ok := w.(http.Hijacker); ok {
				conn, _, _ := hj.Hijack()
				if conn != nil {
					_ = conn.Close()
				}
			}
			return
		}

		_, _ = w.Write(data)
	})

	// 3. Mirror proxy endpoint (e.g. /ghproxy/<target_url>)
	mux.HandleFunc("/ghproxy/", func(w http.ResponseWriter, r *http.Request) {
		m.mu.RLock()
		failCode := m.mirrorFailCode
		delay := m.delayDownload
		m.mu.RUnlock()

		if delay > 0 {
			time.Sleep(delay)
		}

		if failCode != 0 {
			http.Error(w, "Mirror Proxy Failure", failCode)
			return
		}

		target := strings.TrimPrefix(r.URL.Path, "/ghproxy")
		if idx := strings.Index(target, "/releases/"); idx != -1 {
			target = target[idx:]
		}
		if !strings.HasPrefix(target, "/") {
			target = "/" + target
		}

		m.mu.RLock()
		data, ok := m.releaseFiles[target]
		m.mu.RUnlock()

		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
		_, _ = w.Write(data)
	})

	server := httptest.NewServer(mux)
	m.Server = server
	m.URL = server.URL

	t.Cleanup(func() {
		server.Close()
	})

	return m
}

// RegisterPluginAsset registers a plugin and its zip data, updating index.json.
func (m *MockMarketServer) RegisterPluginAsset(id, name, version, goos, goarch string, zipBytes []byte) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	hash := sha256.Sum256(zipBytes)
	shaHex := hex.EncodeToString(hash[:])
	downloadPath := fmt.Sprintf("/releases/%s-%s-%s-%s.zip", id, version, goos, goarch)
	m.releaseFiles[downloadPath] = zipBytes

	fullDownloadURL := m.URL + downloadPath

	release := MarketRelease{
		Version:     version,
		TargetOS:    goos,
		TargetArch:  goarch,
		DownloadURL: fullDownloadURL,
		SHA256:      shaHex,
		PublishedAt: time.Now().UTC().Format(time.RFC3339),
	}

	found := false
	for i, p := range m.catalog.Plugins {
		if p.ID == id {
			m.catalog.Plugins[i].Releases = append(m.catalog.Plugins[i].Releases, release)
			found = true
			break
		}
	}
	if !found {
		m.catalog.Plugins = append(m.catalog.Plugins, MarketPluginItem{
			ID:          id,
			Name:        name,
			Version:     version,
			Description: "Mock plugin description",
			Releases:    []MarketRelease{release},
		})
	}

	return shaHex
}

// SetRawCatalogJSON sets raw bytes to be served at /index.json (useful for testing malformed JSON or schema version mismatch).
func (m *MockMarketServer) SetRawCatalogJSON(raw []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rawCatalogJSON = raw
}

// SetMirrorFailure configures the mirror endpoint to return an error status (e.g. 502/504).
func (m *MockMarketServer) SetMirrorFailure(statusCode int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mirrorFailCode = statusCode
}

// SetDownloadDelay sets an artificial delay before serving releases.
func (m *MockMarketServer) SetDownloadDelay(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.delayDownload = d
}

// SetAbortMidway configures the server to abort the connection after writing byteThreshold bytes.
func (m *MockMarketServer) SetAbortMidway(byteThreshold int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.abortMidway = byteThreshold
}
