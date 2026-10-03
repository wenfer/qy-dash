package web

import "embed"

// FS holds the embedded web static assets
//
//go:embed *
var FS embed.FS
