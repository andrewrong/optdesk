package reconcile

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
	redacted   = "[redacted]"
	maxErrText = 300
)

// safeErrText makes the text of a job error fit for the log: credentials are replaced by
// [redacted], control characters become one space, and the result is at most 300 bytes.
func safeErrText(s string) string {
	s = reDSN.ReplaceAllString(s, redacted)                // rule 1: a postgres DSN
	s = reUserinfoURL.ReplaceAllString(s, redacted)        // rule 1: a URL with userinfo
	s = reSecretPair.ReplaceAllString(s, "${1}="+redacted) // rule 2: key=value secrets
	s = reAuthzHeader.ReplaceAllString(s, "${1}"+redacted) // rule 3: Authorization credential
	s = reControlChars.ReplaceAllString(s, " ")            // rule 4: control characters
	if len(s) > maxErrText {                               // rule 5: cut on a rune boundary
		n := maxErrText
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	return s
}
