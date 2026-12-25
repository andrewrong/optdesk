package main

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

func recaptureFields(market, symbol string) url.Values {
	v := url.Values{"market": {market}}
	if symbol != "" {
		v.Set("symbol", symbol)
	}
	return v
}

// covers: A1
func TestRecapturePostEnqueuesUnderlying(t *testing.T) {
	t.Parallel()
	h, fp, _ := jobConsoleSite(t, true, postNow)
	rec := serve(h, jcRequest(t, "owner-recapture", postKey, recaptureFields("us", "AAPL")))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	want := []jobrequest.Request{{JobID: "option_recapture", Day: "2026-11-06", Scope: "AAPL"}}
	if len(fp.enqueued) != 1 || !sameRequest(fp.enqueued[0], want[0]) {
		t.Fatalf("enqueued %+v, want %+v", fp.enqueued, want)
	}
	// the same click again is the same open request: nothing new is stored.
	rec = serve(h, jcRequest(t, "owner-recapture", postKey, recaptureFields("us", "AAPL")))
	if rec.Code != http.StatusOK || len(fp.open) != 1 {
		t.Fatalf("second click: %d, %d open requests", rec.Code, len(fp.open))
	}
}

// covers: A2
func TestRecapturePostEnqueuesMarket(t *testing.T) {
	t.Parallel()
	h, fp, _ := jobConsoleSite(t, true, postNow)
	rec := serve(h, jcRequest(t, "owner-recapture", postKey, recaptureFields("jp", "")))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	want := jobrequest.Request{JobID: "option_recapture_jp", Day: "2026-11-06"}
	if len(fp.enqueued) != 1 || !sameRequest(fp.enqueued[0], want) {
		t.Fatalf("enqueued %+v, want %+v", fp.enqueued, want)
	}
}

func TestRecapturePostRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, cookie string
		fields       url.Values
		code         int
	}{
		{"no cookie", "", recaptureFields("us", "AAPL"), http.StatusForbidden},
		{"unknown market", postKey, recaptureFields("hk", "AAPL"), http.StatusUnprocessableEntity},
		{"bad symbol", postKey, recaptureFields("us", "A A;"), http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, fp, _ := jobConsoleSite(t, true, postNow)
			rec := serve(h, jcRequest(t, "owner-recapture", tc.cookie, tc.fields))
			if rec.Code != tc.code || len(fp.enqueued) != 0 {
				t.Fatalf("%d, %d enqueues", rec.Code, len(fp.enqueued))
			}
		})
	}
}
