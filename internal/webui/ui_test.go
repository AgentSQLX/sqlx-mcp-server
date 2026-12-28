package webui

import (
	"bytes"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"strings"
	"testing"
)

func TestEmbeddedRoutes(t *testing.T) {
	for _, p := range []string{"/", "/instances", "/tokens", "/instances/example"} {
		r := httptest.NewRecorder()
		Handler().ServeHTTP(r, httptest.NewRequest("GET", p, nil))
		if r.Code != 200 || !strings.Contains(r.Body.String(), "SQLX") {
			t.Fatalf("%s: %d", p, r.Code)
		}
		if r.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s must revalidate HTML: %q", p, r.Header().Get("Cache-Control"))
		}
	}
	// A page that approves access must not be framed, stored or named to others.
	for _, p := range []string{"/device", "/oauth/consent?request=abc"} {
		r := httptest.NewRecorder()
		Handler().ServeHTTP(r, httptest.NewRequest("GET", p, nil))
		h := r.Header()
		if r.Code != 200 || !strings.Contains(r.Body.String(), "SQLX") || h.Get("Cache-Control") != "no-store" ||
			h.Get("X-Frame-Options") != "DENY" || h.Get("Content-Security-Policy") != "frame-ancestors 'none'" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: %d %v", p, r.Code, h)
		}
	}
	for _, p := range []string{"/api/missing", "/missing.js", "/assets/missing.js", "/assets/missing.css", "/assets/missing"} {
		r := httptest.NewRecorder()
		Handler().ServeHTTP(r, httptest.NewRequest("GET", p, nil))
		if r.Code != 404 {
			t.Fatal(p, r.Code)
		}
		if strings.Contains(r.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("%s must not cache a missing asset as immutable", p)
		}
	}
}

func TestEmbeddedBuildAssets(t *testing.T) {
	// Walk the compiled embed.FS, not disk: this includes chunks loaded only by
	// dynamic import, which do not necessarily appear in index.html.
	handler := Handler()
	index, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string][]byte)
	err = fs.WalkDir(assets, "assets", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || (path.Ext(name) != ".js" && path.Ext(name) != ".css") {
			return nil
		}
		body, err := assets.ReadFile(name)
		if err != nil {
			return err
		}
		url := strings.TrimPrefix(name, "assets")
		files[url] = body
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			t.Run(method+url, func(t *testing.T) {
				r := httptest.NewRecorder()
				handler.ServeHTTP(r, httptest.NewRequest(method, url, nil))
				if r.Code != http.StatusOK {
					t.Fatalf("status = %d", r.Code)
				}
				mediaType, _, err := mime.ParseMediaType(r.Header().Get("Content-Type"))
				if err != nil || (path.Ext(name) == ".css" && mediaType != "text/css") || (path.Ext(name) == ".js" && mediaType != "text/javascript" && mediaType != "application/javascript") {
					t.Fatalf("incorrect asset content type: %q", r.Header().Get("Content-Type"))
				}
				if r.Header().Get("X-Content-Type-Options") != "nosniff" {
					t.Fatal("asset is missing nosniff")
				}
				if r.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
					t.Fatal("hashed asset is not immutable-cacheable")
				}
				if method == http.MethodGet && (len(body) == 0 || !bytes.Equal(r.Body.Bytes(), body) || bytes.Equal(r.Body.Bytes(), index)) {
					t.Fatal("response is not the embedded asset bytes")
				}
				if method == http.MethodHead && r.Body.Len() != 0 {
					t.Fatal("HEAD returned a body")
				}
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 2 {
		t.Fatal("build has no embedded JavaScript and CSS assets")
	}
	for _, match := range regexp.MustCompile(`(?:src|href)="(/assets/[^"?#]+)"`).FindAllSubmatch(index, -1) {
		if _, found := files[string(match[1])]; !found {
			t.Errorf("index references an asset absent from embed.FS: %s", match[1])
		}
	}
	// Check module imports and Vite's dynamic dependency maps as well as the
	// entry HTML. A stale/missing lazy chunk must fail this test at build time.
	imports := regexp.MustCompile(`["']((?:\./|/assets/|assets/)[^"'\s]+\.(?:js|css))["']`)
	for url, body := range files {
		if path.Ext(url) != ".js" {
			continue
		}
		for _, match := range imports.FindAllSubmatch(body, -1) {
			reference := string(match[1])
			if strings.HasPrefix(reference, "./") {
				reference = path.Join(path.Dir(url), reference)
			} else if !strings.HasPrefix(reference, "/") {
				reference = "/" + reference
			}
			if _, found := files[reference]; !found {
				t.Errorf("%s references an asset absent from embed.FS: %s", url, reference)
			}
		}
	}
}

func TestEmbeddedHTMLHeadRevalidates(t *testing.T) {
	for _, url := range []string{"/", "/instances", "/tokens", "/instances/example"} {
		r := httptest.NewRecorder()
		Handler().ServeHTTP(r, httptest.NewRequest(http.MethodHead, url, nil))
		if r.Code != http.StatusOK || r.Body.Len() != 0 || r.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("HEAD %s: status=%d bytes=%d cache=%q", url, r.Code, r.Body.Len(), r.Header().Get("Cache-Control"))
		}
	}
}
