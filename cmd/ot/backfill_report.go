package main

import (
	"regexp"
	"unicode/utf8"
)

var (
	reDSN          = regexp.MustCompile(`(?i)\bpostgres(?:ql)?://\S*`)
	reUserinfoURL  = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s/@]*@\S*`)
	reSecretPair   = regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|secret|apikey|api_key|key)=[^\s&;]*`)
	reAuthzHeader  = regexp.MustCompile(`(?i)(authorization:\s*)(?:bearer|basic)\s+[^\s;]+`)
	reControlChars = regexp.MustCompile(`[\p{Cc}]+`)
)

const (
	redactedText = "[redacted]"
	maxErrBytes  = 300
)

// redactErrText makes the text of a job error fit for the output: a postgres DSN and a URL with userinfo,
// the value of password|passwd|pwd|token|secret|apikey|api_key|key pairs and the credential of an
// Authorization header become [redacted], control characters become one space, and the text is cut at
// 300 bytes on a rune boundary. It is the five rules of safeErrText in internal/runner/reconcile, which
// is unexported there (own implementation; the follow-up exports that function and replaces this body).
func redactErrText(s string) string {
	s = reDSN.ReplaceAllString(s, redactedText)
	s = reUserinfoURL.ReplaceAllString(s, redactedText)
	s = reSecretPair.ReplaceAllString(s, "${1}="+redactedText)
	s = reAuthzHeader.ReplaceAllString(s, "${1}"+redactedText)
	s = reControlChars.ReplaceAllString(s, " ")
	if len(s) > maxErrBytes {
		n := maxErrBytes
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	return s
}
