package pgtest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// covers: A1
func TestPgtestConfigExternalWhenPGHOSTSet(t *testing.T) {
	t.Parallel()
	cfg := SelectConfig(envOf(map[string]string{"PGHOST": "db.example"}))
	if cfg.Embedded {
		t.Fatal("PGHOST set must select the external server")
	}
}

// covers: A1
func TestPgtestConfigEmbeddedWhenPGHOSTUnset(t *testing.T) {
	t.Parallel()
	cfg := SelectConfig(envOf(map[string]string{}))
	if !cfg.Embedded {
		t.Fatal("PGHOST unset must select the embedded server")
	}
}

// covers: A3
func TestPgtestCacheDirFromEnv(t *testing.T) {
	t.Parallel()
	got, err := CacheDir(envOf(map[string]string{"FOREMAN_PG_CACHE": "/x/pgcache"}), func() (string, error) {
		return "/cachebase", nil
	})
	if err != nil || got != "/x/pgcache" {
		t.Fatalf("CacheDir = %q, %v; want /x/pgcache", got, err)
	}
}

// covers: A3
func TestPgtestCacheDirDefaultsToUserCache(t *testing.T) {
	t.Parallel()
	got, err := CacheDir(envOf(map[string]string{}), func() (string, error) { return "/cachebase", nil })
	if err != nil || got != "/cachebase/optdesk-pgtest" {
		t.Fatalf("CacheDir = %q, %v; want /cachebase/optdesk-pgtest", got, err)
	}
	_, err = CacheDir(envOf(map[string]string{}), func() (string, error) { return "", errors.New("no home") })
	if err == nil {
		t.Fatal("want an error when the user cache dir is unknown")
	}
}

// covers: A4
func TestPgtestTemplateCopyIsIndependent(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tmpl := filepath.Join(root, "tmpl")
	if err := os.MkdirAll(filepath.Join(tmpl, "base", "1"), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(tmpl, "PG_VERSION"), "16\n")
	write(filepath.Join(tmpl, "base", "1", "rel"), "pages")
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, d := range []string{a, b} {
		if err := CopyDataDir(context.Background(), tmpl, d); err != nil {
			t.Fatal(err)
		}
	}
	read := func(p string) string {
		t.Helper()
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if read(filepath.Join(a, "base", "1", "rel")) != "pages" || read(filepath.Join(b, "PG_VERSION")) != "16\n" {
		t.Fatal("copy differs from the template")
	}
	write(filepath.Join(a, "base", "1", "rel"), "changed")
	if got := read(filepath.Join(tmpl, "base", "1", "rel")); got != "pages" {
		t.Fatalf("template changed to %q", got)
	}
	if got := read(filepath.Join(b, "base", "1", "rel")); got != "pages" {
		t.Fatalf("other copy changed to %q", got)
	}
}

// covers: A5
func TestPgtestEmbeddedSettingsMaxConnections500(t *testing.T) {
	t.Parallel()
	if got := EmbeddedSettings()["max_connections"]; got != "500" {
		t.Fatalf("max_connections = %q, want 500", got)
	}
}

// covers: A5
func TestPgtestEmbeddedPerPackageDirAndPort(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	p1, err := NewPlan(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := NewPlan(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if p1.DataDir == p2.DataDir {
		t.Fatalf("data dirs equal: %s", p1.DataDir)
	}
	if p1.Port == p2.Port || p1.Port == 0 || p2.Port == 0 {
		t.Fatalf("ports %d, %d must be distinct and non-zero", p1.Port, p2.Port)
	}
}

// skipRecorder is a testing.TB that records Skip instead of ending the test.
type skipRecorder struct {
	testing.TB
	skipped bool
}

func (s *skipRecorder) Helper()              {}
func (s *skipRecorder) Skip(...any)          { s.skipped = true }
func (s *skipRecorder) Skipf(string, ...any) { s.skipped = true }
func (s *skipRecorder) SkipNow()             { s.skipped = true }

// covers: A6
func TestPgtestRequireTimescaleSkipsOnEmbedded(t *testing.T) {
	t.Parallel()
	rec := &skipRecorder{TB: t}
	requireTimescale(rec, Config{Embedded: true})
	if !rec.skipped {
		t.Fatal("embedded server has no timescaledb: want skip")
	}
}

// covers: A6
func TestPgtestRequireTimescaleRunsOnExternal(t *testing.T) {
	t.Parallel()
	rec := &skipRecorder{TB: t}
	requireTimescale(rec, Config{})
	if rec.skipped {
		t.Fatal("external server must not skip")
	}
}

// covers: A1
func TestEmbeddedPgDisablesUnixSocket(t *testing.T) {
	t.Parallel()
	got, ok := startParameters()["unix_socket_directories"]
	if !ok || got != "" {
		t.Fatalf("unix_socket_directories = %q (set=%v), want empty string set", got, ok)
	}
}

func TestEmbeddedPgDsnUsesTcp(t *testing.T) {
	t.Parallel()
	env := embeddedEnv(54321)
	if env["PGHOST"] != "127.0.0.1" || env["PGPORT"] != "54321" {
		t.Fatalf("PGHOST/PGPORT = %q/%q, want 127.0.0.1/54321", env["PGHOST"], env["PGPORT"])
	}
}

// covers: A1
func TestRequireTimescaleSkipsAfterEmbeddedStart(t *testing.T) {
	t.Parallel()
	cfg := timescaleConfig(envOf(map[string]string{"PGHOST": "127.0.0.1"}), true)
	rec := &skipRecorder{TB: t}
	requireTimescale(rec, cfg)
	if !rec.skipped {
		t.Fatal("pgtest started the embedded server (PGHOST set by it): want skip")
	}
}

// covers: A2
func TestRequireTimescaleRunsWhenExternalPGHOST(t *testing.T) {
	t.Parallel()
	cfg := timescaleConfig(envOf(map[string]string{"PGHOST": "db.example"}), false)
	rec := &skipRecorder{TB: t}
	requireTimescale(rec, cfg)
	if rec.skipped {
		t.Fatal("external PGHOST, no embedded start: must not skip")
	}
}
