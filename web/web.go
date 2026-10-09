package web

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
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

// Handler returns an http.Handler that serves the embedded React + TypeScript production build
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte("React production build not found in web/dist"))
		})
	}
	return http.FileServer(http.FS(sub))
}
