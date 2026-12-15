package main

import (
	"net/http"
	"strings"
	"testing"
)

// covers: A3
func TestServeCandidatesCompanyQuery(t *testing.T) {
	t.Parallel()
	f := newCandidatesFixture(t, "")
	f.a.deps.optionCandidatesPage = newOptionCandidatesPage // the real page over the demo rows (company key 1)
	h := siteHandler(f.a, candidatesClock, "2026-11-05", siteReaders{cands: demoCandidates{}}, echoHandler, http.NotFoundHandler())

	rec := candidatesGet(t, h, http.MethodGet, "/"+siteCandidatesRoute+"?company=1")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"company_view":{"key":"1"`) {
		t.Errorf("known key: %d, want 200 with company_view of company 1: %.300s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "unknown_company") {
		t.Errorf("known key has the unknown_company gap")
	}

	rec = candidatesGet(t, h, http.MethodGet, "/"+siteCandidatesRoute+"?company=zzz")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `"reason":"unknown_company"`) || strings.Contains(body, `"company_view"`) {
		t.Errorf("unknown key: %d, want 200 with the whole page and an unknown_company gap: %.300s", rec.Code, body)
	}
}
