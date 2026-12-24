package masterchange

import (
	"slices"
	"strings"
	"unicode"
)

// fundWords mark an issuer whose CUSIPs are different securities, not classes of one company.
var fundWords = []string{"TR", "TRUST", "ETF", "ETFS", "FD", "FDS", "FUND", "FUNDS"}

// isFund reports whether a name has one of the fundWords as a word of its own.
func isFund(name string) bool {
	words := strings.FieldsFunc(strings.ToUpper(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return slices.ContainsFunc(words, func(w string) bool { return slices.Contains(fundWords, w) })
}

// sameName is a name in upper case without punctuation, for comparing two spellings.
func sameName(name string) string {
	kept := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, name)
	return strings.Join(strings.Fields(kept), " ")
}
