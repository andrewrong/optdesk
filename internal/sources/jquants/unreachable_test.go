package jquants

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/sources"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

// isUnreachable reports whether err says the source cannot be reached at all.
func isUnreachable(err error) bool {
	u, ok := errors.AsType[interface {
		error
		Unreachable() bool
	}](err)
	return ok && u.Unreachable()
}

// An outage of the source is told apart from the failure of one request; 0 is a request that reaches nothing.
func TestOutageIsUnreachable(t *testing.T) {
	t.Parallel()
	for status, want := range map[int]bool{0: true, 429: true, 502: true, 503: true, 504: true, 500: false, 404: false} {
		do := func(*http.Request) (*http.Response, error) {
			if status == 0 {
				return nil, errors.New("dial failed")
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		src, err := New(sources.EarningsConfig{BaseURL: "http://jq.invalid", APIKey: "k", Symbols: []string{"7203"},
			Doer: doerFunc(do), Sleep: func(context.Context, time.Duration) error { return nil }})
		if err != nil {
			t.Fatal(err)
		}
		_, err = src.Fetch(context.Background())
		if err == nil || isUnreachable(err) != want {
			t.Errorf("status %d: err %v, unreachable %v, want %v", status, err, isUnreachable(err), want)
		}
	}
}
