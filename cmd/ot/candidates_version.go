package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/pages"
)

// Design: R-optdesk-400. GET options/candidates carries an ETag, and a request that names the current one gets a 304
// without a page build. The version is not a list of marks kept beside the builder: every read the builder makes is
// recorded with the digest of its answer, and a later request makes the same reads again (not the option chains, whose
// marks stand for them) and compares. So an input cannot be left out. A reader that keeps what it looked up is made anew
// for a replay. A read that fails gives no ETag.

const (
	// candidateRunAfterOpen is the builder's offset after the open from which a day's rows are expected.
	candidateRunAfterOpen = 5 * time.Minute
	// candidateTokyoClose is the minute of the day, in the page zone, until which the builder opens the yen tab.
	candidateTokyoClose = 15*60 + 30
	// candidateVersions is how many query strings keep their reads.
	candidateVersions = 64
)

// readLog holds the reads of one page build. It is safe for concurrent use.
type readLog struct {
	now func() time.Time
	// builtAt is the time the page is built for, which its time-dependent choices take.
	builtAt time.Time

	mu     sync.Mutex
	reads  []loggedRead
	seen   map[string][sha256.Size]byte
	wired  bool  // the builder was given recording readers
	failed error // why the reads cannot stand for the page, nil while they can
}

type loggedRead struct {
	key  string
	read func(context.Context) (any, error)
}

func newReadLog(now func() time.Time) *readLog {
	return &readLog{now: now, seen: map[string][sha256.Size]byte{}}
}

func (l *readLog) fail(why error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failLocked(why)
}

// failLocked keeps the first reason.
func (l *readLog) failLocked(why error) {
	if l.failed == nil {
		l.failed = why
	}
}

func digestOf(v any) ([sha256.Size]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return [sha256.Size]byte{}, fmt.Errorf("digest a read: %w", err)
	}
	return sha256.Sum256(b), nil
}

// add keeps the first answer of key; a later different answer means the data changed during the build.
func (l *readLog) add(key string, read func(context.Context) (any, error), v any, err error) {
	var sum [sha256.Size]byte
	if err == nil {
		sum, err = digestOf(v)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.failLocked(fmt.Errorf("read %s: %w", key, err))
		return
	}
	if old, ok := l.seen[key]; ok {
		if old != sum {
			l.failLocked(fmt.Errorf("read %s: changed during the build", key))
		}
		return
	}
	l.seen[key] = sum
	l.reads = append(l.reads, loggedRead{key: key, read: read})
}

// observe makes the read and records it under key.
func observe[T any](ctx context.Context, l *readLog, key string, read func(context.Context) (T, error)) (T, error) {
	v, err := read(ctx)
	l.add(key, func(ctx context.Context) (any, error) { return read(ctx) }, v, err)
	return v, err
}

// versionOf is the ETag of the static part and the answers of the reads. It is weak: the bytes differ in the build
// time and the content encoding.
func versionOf(static string, reads []loggedRead, sums map[string][sha256.Size]byte) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%q", static)
	for _, r := range reads {
		sum := sums[r.key]
		_, _ = fmt.Fprintf(h, "%q%x", r.key, sum)
	}
	return `W/"` + hex.EncodeToString(h.Sum(nil)) + `"`
}

// replayReads makes the reads again and is the version they give now.
func replayReads(ctx context.Context, static string, reads []loggedRead) (string, error) {
	ctx = context.WithValue(ctx, replayKey{}, &replayScope{})
	sums := make(map[string][sha256.Size]byte, len(reads))
	for _, r := range reads {
		v, err := r.read(ctx)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", r.key, err)
		}
		sum, err := digestOf(v)
		if err != nil {
			return "", err
		}
		sums[r.key] = sum
	}
	return versionOf(static, reads, sums), nil
}

type readLogKey struct{}

// readLogOf is the log the request put in ctx, nil when it keeps none.
func readLogOf(ctx context.Context) *readLog {
	l, _ := ctx.Value(readLogKey{}).(*readLog)
	return l
}

// candidateVersioner serves options/candidates with its ETag; one lives as long as the site.
type candidateVersioner struct {
	a       *app
	clk     clock.Clock
	dayFlag string
	rd      siteReaders

	// static is what a page takes besides its reads; nil is staticPart, the candidates page's.
	static func(query string) (string, error)

	mu    sync.Mutex
	reads map[string][]loggedRead // by query string
}

func newCandidateVersioner(a *app, clk clock.Clock, dayFlag string, rd siteReaders) *candidateVersioner {
	return &candidateVersioner{a: a, clk: clk, dayFlag: dayFlag, rd: rd, reads: map[string][]loggedRead{}}
}

// staticPart is what the page takes from the process, the files, the request and the clock, with no read of a store.
func (s *candidateVersioner) staticPart(query string) (string, error) {
	day, err := dayOrDefault(s.clk, s.dayFlag)
	if err != nil {
		return "", err
	}
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		return "", fmt.Errorf("zone Asia/Tokyo: %w", err)
	}
	newYork, err := time.LoadLocation(marketZone)
	if err != nil {
		return "", fmt.Errorf("zone %s: %w", marketZone, err)
	}
	if s.a.profile.Zone == nil {
		return "", fmt.Errorf("%s is not set", zoneEnvName)
	}
	now := s.clk.Now()
	local := now.In(s.a.profile.Zone)
	var margin candidateReaders
	if s.a.profile.Name != "demo" {
		withMarginSources(s.a, s.rd, &margin)
	}
	keys := watchMarketKeys(s.a)
	b, err := json.Marshal([]any{buildIDOf(version), query, day,
		now.In(newYork).Format(dayLayout), now.In(tokyo).Format(dayLayout), local.Format(dayLayout),
		local.Hour()*60+local.Minute() < candidateTokyoClose,
		margin.MarginSources, s.rd.aliasList(), jpWatchNames(s.a), keys("us"), keys("jp")})
	if err != nil {
		return "", fmt.Errorf("static part: %w", err)
	}
	return string(b), nil
}

// serve answers a GET or HEAD of the page: 304 when the request names the current version, else the built page with
// its version, or without one when a read failed.
func (s *candidateVersioner) serve(w http.ResponseWriter, r *http.Request,
	build func(context.Context) ([]byte, error), newHandler pages.NewHandlerFunc) {
	query := r.URL.Query().Encode()
	of := s.staticPart
	if s.static != nil {
		of = s.static
	}
	static, err := of(query)
	usable := err == nil
	if err != nil {
		s.warn(err)
	}
	if asked := r.Header.Get("If-None-Match"); usable && asked != "" {
		if reads, ok := s.kept(query); ok {
			tag, err := replayReads(r.Context(), static, reads)
			switch {
			case err != nil:
				s.warn(err)
				usable = false
			case matches(asked, tag):
				setVersion(w, tag)
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
	}
	log := newReadLog(s.clk.Now)
	vm, err := build(context.WithValue(r.Context(), readLogKey{}, log))
	if err != nil {
		writeBuildError(s.a, w, err)
		return
	}
	if log.failed != nil {
		s.warn(log.failed)
	}
	if usable && log.wired && log.failed == nil {
		s.keep(query, log.reads)
		setVersion(w, versionOf(static, log.reads, log.seen))
	}
	newHandler(vm).ServeHTTP(w, r)
}

func (s *candidateVersioner) warn(err error) {
	s.a.log.Warn("page version not read, the page is built", "component", "ot", "status", "failed", "err", causeText(err))
}

func (s *candidateVersioner) kept(query string) ([]loggedRead, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reads, ok := s.reads[query]
	return reads, ok
}

func (s *candidateVersioner) keep(query string, reads []loggedRead) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.reads[query]; !ok && len(s.reads) >= candidateVersions {
		clear(s.reads)
	}
	s.reads[query] = reads
}

func setVersion(w http.ResponseWriter, tag string) {
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "no-cache")
}

// matches reports whether an If-None-Match header names tag, by the weak comparison.
func matches(header, tag string) bool {
	for part := range strings.SplitSeq(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(part), "W/") == strings.TrimPrefix(tag, "W/") {
			return true
		}
	}
	return false
}
