package pgtest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
)

// Config says which server the pg tests talk to.
type Config struct {
	// Embedded is true when PGHOST is unset: pgtest then starts its own Postgres and sets the libpq variables.
	Embedded bool
	// BinariesPath is OPTDESK_PG_BINARIES: an extracted Postgres tree used as it is, never downloaded or written to.
	BinariesPath string
}

// SelectConfig picks the external server when PGHOST is set (the libpq variables are used as they are) and the embedded
// one otherwise.
func SelectConfig(getenv func(string) string) Config {
	return Config{Embedded: getenv("PGHOST") == "", BinariesPath: getenv("OPTDESK_PG_BINARIES")}
}

// CheckBinaries reports an error naming OPTDESK_PG_BINARIES and the path when dir has no bin/pg_ctl.
func CheckBinaries(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "bin", "pg_ctl")); err != nil {
		return fmt.Errorf("OPTDESK_PG_BINARIES=%s: bin/pg_ctl not found: %w", dir, err)
	}
	return nil
}

// CacheDir is the directory that keeps the extracted Postgres binaries and the initdb template: FOREMAN_PG_CACHE when
// set, else optdesk-pgtest under the user cache directory.
func CacheDir(getenv func(string) string, userCacheDir func() (string, error)) (string, error) {
	if d := getenv("FOREMAN_PG_CACHE"); d != "" {
		return d, nil
	}
	base, err := userCacheDir()
	if err != nil {
		return "", fmt.Errorf("user cache dir: %w", err)
	}
	return filepath.Join(base, "optdesk-pgtest"), nil
}

// EmbeddedSettings are the postgresql.conf values of the embedded server; max_connections is what CI sets in test-pg.
func EmbeddedSettings() map[string]string {
	return map[string]string{
		"max_connections":  "500",
		"fsync":            "off",
		"listen_addresses": "127.0.0.1",
	}
}

// Plan is where one test package's embedded server lives.
type Plan struct {
	DataDir    string
	RuntimeDir string
	Port       int
}

// NewPlan allocates a data directory under root and a free port, both of this test package alone.
func NewPlan(ctx context.Context, root string) (Plan, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return Plan{}, fmt.Errorf("make run root: %w", err)
	}
	dir, err := os.MkdirTemp(root, "run-")
	if err != nil {
		return Plan{}, fmt.Errorf("make run dir: %w", err)
	}
	port, err := freePort(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("find free port: %w", err)
	}
	return Plan{DataDir: filepath.Join(dir, "data"), RuntimeDir: filepath.Join(dir, "rt"), Port: port}, nil
}

// CopyDataDir copies the data directory src to dst; the copy shares nothing with src. On macOS it asks cp for a
// clonefile copy first, which is instant; everywhere else (and when that fails) the files are copied one by one.
func CopyDataDir(ctx context.Context, src, dst string) error {
	if runtime.GOOS == "darwin" {
		if err := exec.CommandContext(ctx, "cp", "-c", "-R", src, dst).Run(); err == nil {
			return nil
		}
		_ = os.RemoveAll(dst)
	}
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case info.IsDir():
			return os.MkdirAll(target, 0o700)
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		return copyFile(p, target, info.Mode().Perm())
	})
}

func copyFile(src, dst string, perm os.FileMode) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	_, err = io.Copy(out, in)
	return err
}

// RequireTimescale skips the test on the embedded server, which has no timescaledb extension, also after pgtest
// started it and set PGHOST; with an external PGHOST and no embedded start it does nothing.
func RequireTimescale(t testing.TB) {
	t.Helper()
	requireTimescale(t, timescaleConfig(os.Getenv, embeddedStarted.Load()))
}

// timescaleConfig is the server config RequireTimescale decides on: SelectConfig from the environment plus the record
// of whether pgtest started the embedded server.
func timescaleConfig(getenv func(string) string, started bool) Config {
	cfg := SelectConfig(getenv)
	cfg.Embedded = cfg.Embedded || started
	return cfg
}

func requireTimescale(t testing.TB, cfg Config) {
	t.Helper()
	if cfg.Embedded {
		t.Skip("embedded postgres has no timescaledb extension; set PGHOST to run against a TimescaleDB server")
	}
}

const (
	embeddedUser = "postgres"
	embeddedPass = "postgres"
	embeddedDB   = "postgres"
	pgVersion    = embeddedpostgres.V15
)

var (
	serverMu  sync.Mutex
	server    *embeddedpostgres.EmbeddedPostgres
	serverDir string
	serverErr error
	serverSet bool
	// embeddedStarted records that pgtest started the embedded server itself (StartEmbedded sets PGHOST then, so PGHOST
	// alone cannot tell it from an external server).
	embeddedStarted atomic.Bool
)

// StartEmbedded starts this test package's embedded server (once) and sets the libpq variables of the test binary
// (PGHOST, PGPORT, PGUSER, PGPASSWORD, PGDATABASE, PGSSLMODE) so that the pg tests connect to it. It ignores PGHOST.
func StartEmbedded(ctx context.Context) error {
	serverMu.Lock()
	defer serverMu.Unlock()
	if serverSet {
		return serverErr
	}
	serverSet = true
	serverErr = startEmbedded(ctx)
	return serverErr
}

// StopEmbedded stops the server StartEmbedded started and removes its directories. It is safe to call without a start.
func StopEmbedded() error {
	serverMu.Lock()
	defer serverMu.Unlock()
	if server == nil {
		return nil
	}
	err := server.Stop()
	server = nil
	embeddedStarted.Store(false)
	_ = os.RemoveAll(serverDir)
	serverSet = false
	return err
}

// Main runs a package's tests and stops the embedded server afterwards; a package's TestMain may call it.
func Main(m *testing.M) {
	code := m.Run()
	_ = StopEmbedded()
	os.Exit(code)
}

// ensureServer starts the embedded server for the first caller when PGHOST is unset.
func ensureServer(t testing.TB) {
	t.Helper()
	if !SelectConfig(os.Getenv).Embedded {
		return
	}
	if err := StartEmbedded(context.Background()); err != nil {
		t.Fatalf("start embedded postgres: %v", err)
	}
}

func startEmbedded(ctx context.Context) error {
	cache, err := CacheDir(os.Getenv, os.UserCacheDir)
	if err != nil {
		return err
	}
	if err := checkPrebuilt(ctx); err != nil {
		return err
	}
	tmpl, err := ensureTemplate(ctx, cache)
	if err != nil {
		return err
	}
	reapStale(filepath.Join(cache, "run"))
	plan, err := NewPlan(ctx, filepath.Join(cache, "run"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(plan.DataDir), "owner.pid"), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		return err
	}
	if err := CopyDataDir(ctx, tmpl, plan.DataDir); err != nil {
		return fmt.Errorf("copy template: %w", err)
	}
	cfg := baseConfig(cache).Port(uint32(plan.Port)).DataPath(plan.DataDir).RuntimePath(plan.RuntimeDir).
		StartParameters(startParameters())
	srv := embeddedpostgres.NewDatabase(cfg)
	if err := srv.Start(); err != nil {
		return fmt.Errorf("start: %w", err)
	}
	server, serverDir = srv, filepath.Dir(plan.DataDir)
	for k, v := range embeddedEnv(plan.Port) {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	embeddedStarted.Store(true)
	return nil
}

// startParameters are the postgresql.conf values every embedded start passes, the initdb template start included.
// unix_socket_directories is empty so the server listens on TCP only and writes no socket or lock file under /tmp.
func startParameters() map[string]string {
	params := EmbeddedSettings()
	params["unix_socket_directories"] = ""
	return params
}

// embeddedEnv is the libpq environment that points the tests at the embedded server on port.
func embeddedEnv(port int) map[string]string {
	return map[string]string{
		"PGHOST": "127.0.0.1", "PGPORT": strconv.Itoa(port), "PGUSER": embeddedUser,
		"PGPASSWORD": embeddedPass, "PGDATABASE": embeddedDB, "PGSSLMODE": "disable",
	}
}

func checkPrebuilt(ctx context.Context) error {
	if dir := SelectConfig(os.Getenv).BinariesPath; dir != "" {
		if err := CheckBinaries(dir); err != nil {
			return err
		}
		return checkBinariesVersion(ctx, dir)
	}
	return nil
}

func baseConfig(cache string) embeddedpostgres.Config {
	bin := filepath.Join(cache, "bin-"+string(pgVersion))
	if dir := SelectConfig(os.Getenv).BinariesPath; dir != "" {
		bin = dir
	}
	return embeddedpostgres.DefaultConfig().Version(pgVersion).Username(embeddedUser).Password(embeddedPass).
		Database(embeddedDB).BinariesPath(bin).
		CachePath(filepath.Join(cache, "download")).Logger(io.Discard)
}

// ensureTemplate extracts the binaries and runs initdb once into cache/template-<version>, under a file lock because
// test packages run as parallel processes. It returns the template directory.
func ensureTemplate(ctx context.Context, cache string) (string, error) {
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", fmt.Errorf("make cache dir: %w", err)
	}
	lock, err := os.OpenFile(filepath.Join(cache, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return "", fmt.Errorf("lock cache: %w", err)
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()
	tmpl := filepath.Join(cache, "template-"+string(pgVersion))
	if _, err := os.Stat(filepath.Join(tmpl, "PG_VERSION")); err == nil {
		return tmpl, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	port, err := freePort(ctx)
	if err != nil {
		return "", err
	}
	rt := filepath.Join(cache, "template-runtime")
	cfg := baseConfig(cache).Port(uint32(port)).DataPath(tmpl).RuntimePath(rt).StartParameters(startParameters())
	srv, err := startTemplate(cfg)
	if err != nil {
		_ = os.RemoveAll(tmpl)
		return "", fmt.Errorf("initdb template: %w", err)
	}
	if err := srv.Stop(); err != nil {
		_ = os.RemoveAll(tmpl)
		return "", fmt.Errorf("stop template server: %w", err)
	}
	return tmpl, nil
}

// binaryRepositories are the Maven repositories the embedded binaries are downloaded from, in order: Maven Central
// first, then a mirror of it for when Central refuses or fails the download (it does so for CI runners at times).
var binaryRepositories = []string{
	"https://repo1.maven.org/maven2",
	"https://maven-central.storage-download.googleapis.com/maven2",
}

// startTemplate starts the template server, trying each binary repository until one serves the binaries.
func startTemplate(cfg embeddedpostgres.Config) (*embeddedpostgres.EmbeddedPostgres, error) {
	var errs []error
	for _, repo := range binaryRepositories {
		srv := embeddedpostgres.NewDatabase(cfg.BinaryRepositoryURL(repo))
		err := srv.Start()
		if err == nil {
			return srv, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", repo, err))
	}
	return nil, errors.Join(errs...)
}

func freePort(ctx context.Context) (int, error) {
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// reapStale stops and removes the servers of earlier test processes that died without stopping theirs (a package
// without pgtest.Main leaves its server running when the test binary exits).
func reapStale(root string) {
	dirs, _ := filepath.Glob(filepath.Join(root, "run-*"))
	for _, d := range dirs {
		raw, err := os.ReadFile(filepath.Join(d, "owner.pid"))
		if err != nil {
			continue
		}
		if pid, err := strconv.Atoi(string(raw)); err == nil && pid > 0 && syscall.Kill(pid, 0) == nil {
			continue
		}
		stopStale(d)
		_ = os.RemoveAll(d)
	}
}

func stopStale(dir string) {
	raw, err := os.ReadFile(filepath.Join(dir, "data", "postmaster.pid"))
	if err != nil {
		return
	}
	var pid int
	if _, err := fmt.Sscanf(string(raw), "%d", &pid); err == nil && pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGINT)
	}
}
