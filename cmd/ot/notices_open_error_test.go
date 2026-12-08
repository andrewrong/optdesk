package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

// noticesOpenFailure runs noticesPageNamed with a pages line of dsn and an account store that fails with cause.
func noticesOpenFailure(t *testing.T, dsn string, cause error) error {
	t.Helper()
	env := store.DSNEnvPages + "=" + dsn + "\n" + store.DSNEnvAccount + "=account-dsn\n" + store.DSNEnvCandidate + "=candidate-dsn\n" +
		store.DSNEnvEvents + "=events-dsn\n" + envAccountSockets + "=/s/m,/s/b\n"
	f := newNoticesFixture(t, env)
	f.a.profile.Name = "real"
	f.a.deps.openAccount = func(context.Context, string) (store.AccountStore, error) { return nil, cause }
	_, _, err := noticesPageNamed(t.Context(), f.a)
	if err == nil {
		t.Fatal("no error")
	}
	return err
}

func TestNoticesPageOpenFailureKeepsCause(t *testing.T) {
	t.Parallel()
	// covers: A1
	err := noticesOpenFailure(t, "pages-dsn", errors.New("connection refused by host"))
	got := err.Error()
	if !strings.HasPrefix(got, "open stores with OT_PG_DSN_PAGES failed") || !strings.Contains(got, "connection refused by host") {
		t.Fatalf("error %q", got)
	}
}

func TestNoticesPageOpenFailureRedactsDSN(t *testing.T) {
	t.Parallel()
	// covers: A2
	u := url.URL{Scheme: "postgres", User: url.UserPassword("reader", "s3cretpw"), Host: net.JoinHostPort("dbhost", "5432"), Path: "/pages"}
	dsn := u.String()
	err := noticesOpenFailure(t, dsn, errors.New("dial "+dsn+": password s3cretpw rejected"))
	got := err.Error()
	if strings.Contains(got, "s3cretpw") || strings.Contains(got, dsn) {
		t.Fatalf("error leaks the secret: %q", got)
	}
	if !strings.HasPrefix(got, "open stores with OT_PG_DSN_PAGES failed") || !strings.Contains(got, "rejected") {
		t.Fatalf("error %q", got)
	}
}
