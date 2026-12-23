package host

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

// Serve only the Vite entry and its hashed assets. Unknown API paths must
// never fall through to the SPA, even with an Accept: text/html header.
var assetFile = regexp.MustCompile(`^/assets/[a-zA-Z0-9_-]+\.(css|js|svg|woff2)$`)

func mountConsole(r chi.Router, dir string) (*os.Root, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("web directory unavailable")
	}
	index, err := fs.ReadFile(root.FS(), "index.html")
	if err != nil || !strings.Contains(string(index), "/assets/") {
		root.Close()
		return nil, errors.New("missing web build")
	}
	page := func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; form-action 'self'")
		_, _ = w.Write(index)
	}
	r.Get("/", page)
	r.Get("/console", page)
	r.Get("/console/*", page)
	files := http.FileServerFS(root.FS())
	r.Get("/assets/*", func(w http.ResponseWriter, r *http.Request) {
		if !assetFile.MatchString(r.URL.Path) {
			httpx.Fail(w, 404, "not_found")
			return
		}
		info, err := root.Stat(strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil || !info.Mode().IsRegular() {
			httpx.Fail(w, 404, "not_found")
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
	return root, nil
}
