package embed

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAssets(t *testing.T) {
	t.Parallel()
	h := newAssets(fstest.MapFS{
		"assets/a.js": {Data: []byte("console.log(1)")},
		"index.html":  {Data: []byte("<html>")},
		"x":           {Data: []byte("secret")},
	})
	t.Run("file", func(t *testing.T) {
		t.Parallel()
		rec := get(t, h, http.MethodGet, "/assets/a.js")
		if rec.Code != http.StatusOK || rec.Body.String() != "console.log(1)" {
			t.Fatalf("status = %d body = %q", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
			t.Fatalf("content type = %q", ct)
		}
	})
	for _, p := range []string{"/assets/missing", "/index.html", "/assets/../x", "/assets/"} {
		t.Run("404 "+p, func(t *testing.T) {
			t.Parallel()
			if rec := get(t, h, http.MethodGet, p); rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", rec.Code)
			}
		})
	}
	t.Run("POST", func(t *testing.T) {
		t.Parallel()
		if rec := get(t, h, http.MethodPost, "/assets/a.js"); rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", rec.Code)
		}
	})
}

// covers: A2
func TestAssetsHashedFileImmutable(t *testing.T) {
	t.Parallel()
	// The first two names are the ones the live page referenced on 2026-12-25.
	names := []string{"index-DjpRjcd9.js", "index-BpdY9KoA.css", "inter-latin-B-x1_a9Z.woff2"}
	fsys := fstest.MapFS{}
	for _, n := range names {
		fsys["assets/"+n] = &fstest.MapFile{Data: []byte("x")}
	}
	h := newAssets(fsys)
	for _, n := range names {
		for _, m := range []string{http.MethodGet, http.MethodHead} {
			rec := get(t, h, m, "/assets/"+n)
			if got := rec.Header().Get("Cache-Control"); rec.Code != http.StatusOK || got != "public, max-age=31536000, immutable" {
				t.Fatalf("%s %s: status = %d Cache-Control = %q", m, n, rec.Code, got)
			}
		}
	}
}

// covers: A3
func TestAssetsNoLongCacheWithoutHash(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{}
	// Names without a build fingerprint, some with a last part that looks a little like one.
	unhashed := []string{"a.js", "logo.svg", "site-settings.css", "inter-cyrillic.woff2", "app-DjpRjcd.js", "DjpRjcd9.js"}
	for _, n := range append([]string{"index-DjpRjcd9.js"}, unhashed...) {
		fsys["assets/"+n] = &fstest.MapFile{Data: []byte("x")}
	}
	h := newAssets(fsys)
	cases := []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/assets/missing-DjpRjcd9.js", http.StatusNotFound},
		{http.MethodPost, "/assets/index-DjpRjcd9.js", http.StatusMethodNotAllowed},
	}
	for _, n := range unhashed {
		cases = append(cases, struct {
			method, path string
			status       int
		}{http.MethodGet, "/assets/" + n, http.StatusOK})
	}
	for _, c := range cases {
		rec := get(t, h, c.method, c.path)
		if got := rec.Header().Get("Cache-Control"); rec.Code != c.status || got != "" {
			t.Fatalf("%s %s: status = %d Cache-Control = %q", c.method, c.path, rec.Code, got)
		}
	}
}
