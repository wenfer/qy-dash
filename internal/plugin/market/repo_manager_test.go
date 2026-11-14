package market

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/store"
	_ "modernc.org/sqlite"
)

func setupTestDB(t *testing.T) *store.SettingsRepository {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return store.NewSettingsRepository(db)
}

func TestNormalizeRepositoryURL(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "github.com/wenfer/qy-plugins",
			expected: "https://raw.githubusercontent.com/wenfer/qy-plugins/main/index.json",
		},
		{
			input:    "https://github.com/wenfer/qy-plugins/",
			expected: "https://raw.githubusercontent.com/wenfer/qy-plugins/main/index.json",
		},
		{
			input:    "https://github.com/user/repo.git",
			expected: "https://raw.githubusercontent.com/user/repo/main/index.json",
		},
		{
			input:    "https://github.com/user/repo/blob/dev/my-index.json",
			expected: "https://raw.githubusercontent.com/user/repo/dev/my-index.json",
		},
		{
			input:    "https://raw.githubusercontent.com/wenfer/qy-plugins/main/index.json",
			expected: "https://raw.githubusercontent.com/wenfer/qy-plugins/main/index.json",
		},
		{
			input:    "https://custom-market.example.com/index.json",
			expected: "https://custom-market.example.com/index.json",
		},
		{
			input:    "https://custom-market.example.com/plugins/",
			expected: "https://custom-market.example.com/plugins/index.json",
		},
	}

	for _, tc := range tests {
		actual, err := NormalizeRepositoryURL(tc.input)
		if err != nil {
			t.Fatalf("NormalizeRepositoryURL(%q) unexpected error: %v", tc.input, err)
		}
		if actual != tc.expected {
			t.Errorf("NormalizeRepositoryURL(%q) = %q, expected %q", tc.input, actual, tc.expected)
		}
	}
}

func TestRepositoryManager_Lifecycle(t *testing.T) {
	settingsRepo := setupTestDB(t)
	mgr := NewRepositoryManager(settingsRepo)

	// 1. Initial list should contain default official repo
	repos := mgr.List()
	if len(repos) != 1 {
		t.Fatalf("Expected 1 default repo, got %d", len(repos))
	}
	if repos[0].ID != "official" || !repos[0].IsDefault || repos[0].URL != DefaultCatalogURL {
		t.Fatalf("Unexpected default repo: %+v", repos[0])
	}

	// 2. Cannot delete default repo
	err := mgr.Delete("official")
	if err == nil {
		t.Fatal("Expected error when deleting official repository, got nil")
	}

	// 3. Add custom third-party repo
	custom, err := mgr.Add(PluginRepository{
		Name:    "社区精品插件源",
		URL:     "github.com/community/qy-community-plugins",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("Add third-party repository failed: %v", err)
	}
	if custom.IsDefault {
		t.Error("Expected custom repo to have IsDefault=false")
	}
	if custom.URL != "https://raw.githubusercontent.com/community/qy-community-plugins/main/index.json" {
		t.Errorf("URL was not normalized: %s", custom.URL)
	}

	// 4. Duplicate URL rejected
	_, err = mgr.Add(PluginRepository{
		Name: "重复源",
		URL:  "https://raw.githubusercontent.com/community/qy-community-plugins/main/index.json",
	})
	if err == nil {
		t.Fatal("Expected error for duplicate repository URL, got nil")
	}

	// 5. Toggle repo
	err = mgr.Toggle(custom.ID, false)
	if err != nil {
		t.Fatalf("Toggle failed: %v", err)
	}
	got, found := mgr.Get(custom.ID)
	if !found || got.Enabled {
		t.Errorf("Expected repo to be disabled, got %+v", got)
	}

	// 6. Persistence reload
	mgr2 := NewRepositoryManager(settingsRepo)
	repos2 := mgr2.List()
	if len(repos2) != 2 {
		t.Fatalf("Expected 2 repos after reload, got %d", len(repos2))
	}

	// 7. Delete custom repo
	err = mgr2.Delete(custom.ID)
	if err != nil {
		t.Fatalf("Delete custom repo failed: %v", err)
	}
	if len(mgr2.List()) != 1 {
		t.Fatalf("Expected 1 repo after deletion, got %d", len(mgr2.List()))
	}
}

func TestRepositoryManager_TestRepository(t *testing.T) {
	mockCatalog := MarketCatalog{
		Version:   1,
		UpdatedAt: time.Now().Format(time.RFC3339),
		Plugins: []MarketPlugin{
			{
				ID:          "mock-plugin-1",
				Name:        "Mock Plugin One",
				Version:     "1.0.0",
				Description: "Test plugin from custom repository",
			},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(mockCatalog)
	}))
	defer server.Close()

	mgr := NewRepositoryManager(nil)
	cat, normURL, err := mgr.TestRepository(context.Background(), server.URL+"/index.json", server.Client(), nil)
	if err != nil {
		t.Fatalf("TestRepository failed: %v", err)
	}
	if cat.Version != 1 || len(cat.Plugins) != 1 || cat.Plugins[0].ID != "mock-plugin-1" {
		t.Fatalf("Unexpected catalog: %+v", cat)
	}
	if normURL != server.URL+"/index.json" {
		t.Errorf("Unexpected normalized URL: %s", normURL)
	}
}

func TestCatalogClient_MultiRepoAggregation(t *testing.T) {
	// Repo 1: Official
	cat1 := MarketCatalog{
		Version:   1,
		UpdatedAt: time.Now().Format(time.RFC3339),
		Plugins: []MarketPlugin{
			{
				ID:          "official-plugin",
				Name:        "Official Plugin",
				Version:     "1.0.0",
				Description: "Core plugin",
			},
		},
	}
	s1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(cat1)
	}))
	defer s1.Close()

	// Repo 2: Third-party
	cat2 := MarketCatalog{
		Version:   1,
		UpdatedAt: time.Now().Format(time.RFC3339),
		Plugins: []MarketPlugin{
			{
				ID:          "community-plugin",
				Name:        "Community Plugin",
				Version:     "2.0.0",
				Description: "Third party plugin",
			},
		},
	}
	s2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(cat2)
	}))
	defer s2.Close()

	repoMgr := NewRepositoryManager(nil)
	// Update official repo to s1 URL
	_ = repoMgr.Update(PluginRepository{
		ID:      "official",
		Name:    "官方源",
		URL:     s1.URL + "/index.json",
		Enabled: true,
	})
	// Add repo 2
	r2, err := repoMgr.Add(PluginRepository{
		Name:    "第三方源",
		URL:     s2.URL + "/index.json",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("Failed to add repo 2: %v", err)
	}

	client := NewCatalogClient(CatalogConfig{
		RepoManager: repoMgr,
		CacheTTL:    1 * time.Second,
	}, nil, s1.Client())

	ctx := context.Background()
	catalog, err := client.FetchCatalog(ctx, true)
	if err != nil {
		t.Fatalf("FetchCatalog failed: %v", err)
	}

	if len(catalog.Plugins) != 2 {
		t.Fatalf("Expected 2 aggregated plugins, got %d", len(catalog.Plugins))
	}

	// Verify plugin 1 has repo info
	p1 := catalog.Plugins[0]
	if p1.ID != "official-plugin" || p1.RepoID != "official" {
		t.Errorf("Unexpected p1: %+v", p1)
	}

	// Verify plugin 2 has repo info
	p2 := catalog.Plugins[1]
	if p2.ID != "community-plugin" || p2.RepoID != r2.ID {
		t.Errorf("Unexpected p2: %+v", p2)
	}

	// Test GetPlugin with scoped repo ID
	got, err := client.GetPlugin(ctx, "community-plugin@"+r2.ID)
	if err != nil || got.ID != "community-plugin" {
		t.Fatalf("GetPlugin with scoped repo failed: %v, got %+v", err, got)
	}
}
