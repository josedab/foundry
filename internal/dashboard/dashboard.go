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

// PlaygroundHandler returns an http.Handler that serves the playground SPA.
func PlaygroundHandler(logger *slog.Logger) http.Handler {
	subFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		logger.Error("failed to create playground sub-filesystem", slog.String("error", err.Error()))
		return http.NotFoundHandler()
	}
	readFS, ok := subFS.(fs.ReadFileFS)
	if !ok {
		logger.Error("playground sub-filesystem does not support ReadFile")
		return http.NotFoundHandler()
	}
	// Read the file once at init time to avoid repeated I/O per request.
	playgroundHTML, err := readFS.ReadFile("playground.html")
	if err != nil {
		logger.Error("failed to read playground.html", slog.String("error", err.Error()))
		return http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'self'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, err := w.Write(playgroundHTML); err != nil {
			logger.Error("failed to write playground response", slog.String("error", err.Error()))
		}
	})
}
