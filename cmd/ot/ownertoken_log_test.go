package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// covers: A2
func TestGuardOwnerPostLogsRefusal(t *testing.T) {
	t.Parallel()
	const token = "fake-fake-fake-fake-fake-fake-fake-fake"
	cases := []struct {
		name, contentType, cookie, tok, reason string
	}{
		{"content type", "text/plain", token, token, "content-type"},
		{"no cookie", "application/x-www-form-urlencoded", "", token, "no cookie"},
		{"mismatch", "application/x-www-form-urlencoded", "wrong-value-wrong-value-wrong-value-x", token, "token mismatch"},
		{"unset", "application/x-www-form-urlencoded", token, "", "token not configured"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			e := &ownerEdit{token: c.tok, log: slog.New(slog.NewTextHandler(&buf, nil))}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/owner-recapture", strings.NewReader("a=1"))
			r.Header.Set("Content-Type", c.contentType)
			if c.cookie != "" {
				r.AddCookie(&http.Cookie{Name: ownerCookie, Value: c.cookie})
			}
			w := httptest.NewRecorder()
			if guardOwnerPost(w, r, e) {
				t.Fatal("guard let the request pass")
			}
			out := buf.String()
			for _, want := range []string{"level=WARN", "/owner-recapture", c.reason} {
				if !strings.Contains(out, want) {
					t.Errorf("log %q lacks %q", out, want)
				}
			}
			if strings.Contains(out, "secret") || strings.Contains(out, c.cookie) && c.cookie != "" {
				t.Errorf("log leaks a token: %q", out)
			}
		})
	}
}
