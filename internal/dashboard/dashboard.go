// Package dashboard provides an embedded web dashboard for Foundry.
package dashboard

import (
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
)

//go:embed static/*
var staticFiles embed.FS

// Handler returns an http.Handler that serves the embedded dashboard SPA.
func Handler(logger *slog.Logger) http.Handler {
	subFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		logger.Error("failed to create dashboard sub-filesystem", slog.String("error", err.Error()))
		return http.NotFoundHandler()
	}
	return http.FileServer(http.FS(subFS))
}
