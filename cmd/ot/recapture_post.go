package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// Design: R-optdesk-185. The candidates page posts a manual re-capture (the request of R-optdesk-184) here: one
// underlying (symbol) or one whole market (no symbol). The guard, the store opening and the fixed texts are those of
// the job console post; the route needs the owner edit but not --live-quotes.

// recapturePostRoute is the address of the re-capture post, under the site root.
const recapturePostRoute = "owner-recapture"

var recaptureSymbolPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,15}$`)

// recaptureMarketOfForm is the market of the field "market": us or jp.
func recaptureMarketOfForm(v string) (recaptureMarket, bool) {
	switch v {
	case "us":
		return recaptureMarkets[0], true
	case "jp":
		return recaptureMarkets[1], true
	}
	return recaptureMarket{}, false
}

// postOwnerRecapture serves POST /owner-recapture: the guard first, then the fields market and symbol; it enqueues the
// request of the market for today in the market zone and answers 200 with {"id":N,"existing":bool}. An open request
// with the same scope is the one answered, so a repeated click queues nothing.
func postOwnerRecapture(a *app, clk clock.Clock, rd siteReaders, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !guardOwnerPost(w, r, rd.edit) {
		return
	}
	m, ok := recaptureMarketOfForm(r.PostForm.Get("market"))
	symbol := r.PostForm.Get("symbol")
	loc, err := time.LoadLocation(m.zone)
	if !ok || err != nil || (symbol != "" && !recaptureSymbolPattern.MatchString(symbol)) {
		refusePage(w, textBadForm, http.StatusUnprocessableEntity)
		return
	}
	req := jobrequest.Request{JobID: m.jobID, Day: clk.Now().In(loc).Format(time.DateOnly), Scope: symbol}
	o, ok := jobRequestOpenersOf(a.deps)
	_, dsn, reason, err := a.ownerEditSecrets()
	if !ok || o.Poster == nil || err != nil || reason != "" {
		storeFailed(a, w, "recapture post: no poster")
		return
	}
	st, err := o.Poster(r.Context(), dsn)
	if err != nil {
		storeFailed(a, w, "recapture post: cannot open the store")
		return
	}
	defer func() { _ = st.Close() }()
	res, err := st.Enqueue(r.Context(), req)
	switch {
	case err != nil:
		storeFailed(a, w, "recapture post: enqueue failed")
	case res.Outcome == jobrequest.EnqueueWithdrawing:
		refusePage(w, textWithdrawing, http.StatusConflict)
	case res.Outcome == jobrequest.EnqueueCreated || res.Outcome == jobrequest.EnqueueExisting:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": res.Row.ID, "existing": res.Outcome == jobrequest.EnqueueExisting})
	default:
		storeFailed(a, w, "recapture post: the queue was busy")
	}
}

// queuePostOf is the post of a route that writes the request queue: the job console and the re-capture; nil for any
// other path.
func queuePostOf(path string) func(*app, clock.Clock, siteReaders, http.ResponseWriter, *http.Request) {
	switch path {
	case jobConsolePostRoute:
		return postOwnerJobConsole
	case recapturePostRoute:
		return postOwnerRecapture
	}
	return nil
}
