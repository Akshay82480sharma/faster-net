// Package ui provides the FasterNet v3.0 embedded desktop application UI.
package ui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed web/*
var webFS embed.FS

// Handler returns an http.Handler that serves the embedded desktop UI.
func Handler() http.Handler {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	return http.FileServer(http.FS(sub))
}
