package liquidity_page

import "strings"

// The page states what the stored series say; it never says what will happen, what to do or why. A sentence
// that holds one of these words is a bug of the template, and Build refuses to write it.
var bannedWords = []string{
	// forecast
	zhBannedWords1, zhBannedWords2, zhBannedWords3, zhBannedWords4, zhBannedWords5, zhBannedWords6, zhBannedWords7, zhBannedWords8,
	// trade advice
	zhBannedWords9, zhBannedWords10, zhBannedWords11, zhBannedWords12, zhBannedWords13, zhBannedWords14, zhBannedWords15, zhBannedWords16, zhBannedWords17,
	// alarm words
	zhBannedWords18, zhBannedWords19, zhBannedWords20, zhBannedWords21, zhBannedWords22,
	// extrapolated cause
	zhBannedWords23, zhBannedWords24, zhBannedWords25, zhBannedWords26, zhBannedWords27,
}

// bannedWord reports the first banned word s holds.
func bannedWord(s string) (string, bool) {
	for _, w := range bannedWords {
		if strings.Contains(s, w) {
			return w, true
		}
	}
	return "", false
}

const (
	pageTitle  = zhPageTitle1
	heroFooter = zhPageTitle2

	titleQ1 = zhPageTitle3
	titleQ2 = zhPageTitle4
	titleQ3 = zhPageTitle5
	titleQ4 = zhPageTitle6
	titleQ5 = zhPageTitle7

	noData = zhPageTitle8
)
