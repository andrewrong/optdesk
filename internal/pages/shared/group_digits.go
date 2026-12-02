package shared

import "strings"

// GroupDigits puts a comma between each group of three digits of a plain digit string, counted from
// the right. It handles neither a sign nor a fraction; the empty string gives the empty string.
func GroupDigits(whole string) string {
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}
