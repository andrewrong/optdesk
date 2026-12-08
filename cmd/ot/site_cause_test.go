package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

// fakeDSN is built at run time so no URL with credentials is written in the source.
var fakeDSN = "postgres" + "://ot:" + "hunter2pw" + "@db:5432/x"

func TestServeHealthFailedLogsCause(t *testing.T) {
	t.Parallel()
	// covers: A1
	_, out := siteHealthGet(t, &healthSeries{err: errors.New("dial tcp: connection refused")}, http.MethodGet)
	if !strings.Contains(out, "serve health failed") || !strings.Contains(out, "connection refused") || !strings.Contains(out, "err=") {
		t.Fatalf("log %q", out)
	}
}

func TestOpenStoresFailureKeepsCause(t *testing.T) {
	t.Parallel()
	// covers: A2
	var closed atomic.Int32
	a := sessionApp(t, &closed)
	a.deps.openSessionDay = func(context.Context, string) (store.SessionDayStore, error) {
		return nil, errors.New("dial tcp 127.0.0.1:5432: connection refused")
	}
	_, _, err := openSiteReaders(t.Context(), a)
	if err == nil || !strings.Contains(err.Error(), "open stores with OT_PG_DSN_PAGES failed") ||
		!strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("err %v", err)
	}
}

func TestServeErrorLogRedactsDSNPassword(t *testing.T) {
	t.Parallel()
	// covers: A3
	_, out := siteHealthGet(t, &healthSeries{err: errors.New("connect " + fakeDSN + " failed")}, http.MethodGet)
	if !strings.Contains(out, "serve health failed") || strings.Contains(out, "hunter2pw") || !strings.Contains(out, redactedText) {
		t.Fatalf("log %q", out)
	}
	var closed atomic.Int32
	a := sessionApp(t, &closed)
	a.deps.openSessionDay = func(context.Context, string) (store.SessionDayStore, error) {
		return nil, errors.New("bad dsn " + fakeDSN + " password=hunter2pw")
	}
	_, _, err := openSiteReaders(t.Context(), a)
	if err == nil || strings.Contains(err.Error(), "hunter2pw") || !strings.Contains(err.Error(), redactedText) {
		t.Fatalf("err %v", err)
	}
}

func TestServeHealthFailedStill503(t *testing.T) {
	t.Parallel()
	// A4 protects existing behaviour: status and body stay as they are.
	rec, _ := siteHealthGet(t, &healthSeries{err: errors.New("connection refused")}, http.MethodGet)
	if rec.Code != 503 || strings.TrimSpace(rec.Body.String()) != `{"status":"unavailable"}` {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
}
