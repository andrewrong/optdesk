package main

import (
	"strings"
	"testing"
)

func TestRedactErrText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, in, want string }{
		{"dsn", "dial postgres://u:pw@h/db failed", "dial [redacted] failed"},
		{"userinfo url", "get https://user:pw@host/x", "get [redacted]"},
		{"token pair", "bad token=abc123 here", "bad token=[redacted] here"},
		{"authorization", "Authorization: Bearer abc.def", "Authorization: [redacted]"},
		{"control", "a\x00\n\tb", "a b"},
		{"plain", "boom", "boom"},
	} {
		if got := redactErrText(tc.in); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	long := strings.Repeat("é", 200)
	got := redactErrText(long)
	if len(got) != 300 || !strings.HasPrefix(long, got) {
		t.Fatalf("len %d", len(got))
	}
	if got := redactErrText(strings.Repeat("x", 301)); len(got) != 300 {
		t.Fatalf("len %d", len(got))
	}
}
