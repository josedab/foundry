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
	fileServer := http.FileServer(http.FS(subFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		// Override the global CSP for the dashboard SPA which uses inline script/style
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'self'")
		fileServer.ServeHTTP(w, r)
	})
}
