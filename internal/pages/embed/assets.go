package embed

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

var zeroTime time.Time

const assetsPrefix = "/assets/"

// immutableCache lets a browser keep a file for a year without asking again.
const immutableCache = "public, max-age=31536000, immutable"

// buildHash matches the end of a name the bundler wrote: "-", its 8 character content hash and the extension.
var buildHash = regexp.MustCompile(`-([A-Za-z0-9_-]{8})\.[a-z0-9]+$`)

// fingerprinted reports whether name carries a content hash. An all lower case last part such as
// "-settings" is taken for a word: a missed hash costs a download, a mistaken one a year of stale content.
func fingerprinted(name string) bool {
	m := buildHash.FindStringSubmatch(name)
	return m != nil && strings.Trim(m[1], "abcdefghijklmnopqrstuvwxyz") != ""
}

// Assets serves the files of dist/assets for request paths /assets/*. Any other path, a path
// that is not clean and a missing file are 404; a method other than GET and HEAD is 405.
func Assets() http.Handler {
	return newAssets(bundle())
}

func newAssets(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := r.URL.Path
		if !strings.HasPrefix(p, assetsPrefix) || path.Clean(p) != p {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(p, "/")
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if fingerprinted(name) {
			w.Header().Set("Cache-Control", immutableCache)
		}
		// ServeContent sets the type from the extension and answers HEAD without a body.
		http.ServeContent(w, r, path.Base(name), zeroTime, bytes.NewReader(data))
	})
}
