package option_candidates_page

import (
	"net/url"
	"strconv"

	"github.com/andrewrong/optdesk/internal/store"
)

// candidatesPath is the address of the page; a company's "see all" link is candidatesPath?company=<key>.
const candidatesPath = "/options/candidates"

// singleCompanyView says the page lists every row of one company (Config.Company) and where the whole page is.
type singleCompanyView struct {
	Key     string `json:"key"`
	Ticker  string `json:"ticker"`
	Total   int    `json:"total"`
	Text    string `json:"text"`
	BackURL string `json:"back_url"`
}

func companyKey(r store.Candidate) string { return strconv.Itoa(r.UnderlyingID) }

// allURLOf is the address of the page with every row of company key.
func allURLOf(key string) string { return candidatesPath + "?company=" + url.QueryEscape(key) }

// rowsOfCompany keeps the rows of company key.
func rowsOfCompany(rows []store.Candidate, key string) []store.Candidate {
	var out []store.Candidate
	for _, r := range rows {
		if companyKey(r) == key {
			out = append(out, r)
		}
	}
	return out
}

// companyViewOf is the one-company view of c.Company over the rows read, nil when c.Company is empty or no
// short-put row (US or yen) belongs to it. Total counts the put rows of the company.
func companyViewOf(c Config, reads []groupRead) *singleCompanyView {
	if c.Company == "" {
		return nil
	}
	total, ticker := 0, ""
	for _, gr := range reads {
		for _, r := range gr.rows {
			if companyKey(r) != c.Company || r.Kind != kindShortPut {
				continue
			}
			total++
			ticker = r.Issuer
		}
	}
	if total == 0 {
		return nil
	}
	return &singleCompanyView{Key: c.Company, Ticker: ticker, Total: total, BackURL: candidatesPath,
		Text: zhCompanyViewHead + ticker + zhCompanyViewMid + strconv.Itoa(total) + zhCompanyViewTail}
}

// setAllURLs gives every company strip of v the address of its "see all" page.
func setAllURLs(v *tiersView) {
	if v == nil {
		return
	}
	for i := range v.Companies {
		v.Companies[i].AllURL = allURLOf(v.Companies[i].Key)
	}
}
