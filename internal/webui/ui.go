// Package webui serves the self-contained management frontend.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed assets/*
var assets embed.FS

func Handler() http.Handler {
	sub, _ := fs.Sub(assets, "assets")
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(405)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		// Revalidate the entry HTML so it always points at the current hashed
		// chunks; a previously cached HTML document must not pin an old build.
		w.Header().Set("Cache-Control", "no-cache")
		// Another site must not show these pages in a frame: a click there could
		// approve access. The pages that do approve it are not stored either.
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.URL.Path == "/device" || r.URL.Path == "/oauth/consent" {
			w.Header().Set("Cache-Control", "no-store")
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		if info, err := fs.Stat(sub, path); err != nil {
			if strings.HasPrefix(path, "assets/") || strings.Contains(path, ".") {
				http.NotFound(w, r)
				return
			}
			r = r.Clone(r.Context())
			u := *r.URL
			u.Path = "/"
			r.URL = &u
		} else if !info.IsDir() && strings.HasPrefix(path, "assets/") {
			// Vite names build assets by content hash. Retaining these across
			// deployments is safe and lets unchanged vendor chunks stay cached.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		files.ServeHTTP(w, r)
	})
}
