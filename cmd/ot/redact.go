package main

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	reDSN           = regexp.MustCompile(`(?i)\bpostgres(?:ql)?://\S*`)
	reUserinfoURL   = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s/@]*@\S*`)
	reSecretPair    = regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|secret|apikey|api_key|key)=[^\s&;]*`)
	reAuthzHeader   = regexp.MustCompile(`(?i)(authorization:\s*)(?:bearer|basic)\s+[^\s;]+`)
	reScramVerifier = regexp.MustCompile(`SCRAM-SHA-\d+\$\S*`)
	reControlChars  = regexp.MustCompile(`[\p{Cc}]+`)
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
	s = reScramVerifier.ReplaceAllString(s, redactedText)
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

// openStoresError is the error of a failed store open: the fixed message plus the redacted text of the cause.
// The password of the DSN in use is replaced wherever it appears, as well as the DSN itself.
func openStoresError(cause error, dsn string) error {
	if cause == nil {
		return fmt.Errorf("open stores with %s failed", pagesDSNName)
	}
	return fmt.Errorf("open stores with %s failed: %s", pagesDSNName, scrubDSN(cause.Error(), dsn))
}

// scrubDSN is redactErrText of text after the DSN, and the password inside it, are replaced wherever they appear.
func scrubDSN(text, dsn string) string {
	if dsn != "" {
		text = strings.ReplaceAll(text, dsn, redactedText)
	}
	if u, err := url.Parse(dsn); err == nil && u.User != nil {
		if pw, ok := u.User.Password(); ok && pw != "" {
			text = strings.ReplaceAll(text, pw, redactedText)
		}
	}
	return redactErrText(text)
}

// causeError is a fixed message followed by the redacted text of the caught error; errors.Is and errors.As
// still reach the original through Unwrap.
type causeError struct {
	msg   string
	cause error
}

func (e *causeError) Error() string { return e.msg }
func (e *causeError) Unwrap() error { return e.cause }

// causef keeps the message of format and args as the prefix and adds the redacted text of cause.
func causef(cause error, format string, args ...any) error {
	return causefDSN(cause, "", format, args...)
}

// causefDSN is causef that also removes dsn and its password from the cause text.
func causefDSN(cause error, dsn, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if cause == nil {
		return errors.New(msg)
	}
	return &causeError{msg: msg + ": " + scrubDSN(cause.Error(), dsn), cause: cause}
}

// causeText is the redacted text of err for a log attribute; a nil error (a nil store without an error) gives "".
func causeText(err error) string {
	if err == nil {
		return ""
	}
	return redactErrText(err.Error())
}
