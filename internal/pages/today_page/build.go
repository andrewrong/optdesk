// Package today_page builds page.today_page.v1, the page the owner reads first: the macro picture, the
// companies, the account and the days ahead. Every sentence comes from the fixed rules of rules.go.
package today_page

import (
	"context"
	"encoding/json"

	"github.com/andrewrong/optdesk/internal/compute/sectortrendapi"
)

const (
	schemaName = "today_page"
	runID      = "today"
	timeLayout = "2006-01-02T15:04:05-07:00"
)

// Build returns the JSON of page.today_page.v1.
func Build(ctx context.Context, in Input) ([]byte, error) {
	var r read
	var sectorsReason, trendReason, comingReason string
	var trendResult sectortrendapi.Result
	var ahead Coming
	r.macro, r.macroReason = block(ctx, in.Macro)
	r.sectors, sectorsReason = block(ctx, in.Sectors)
	trendResult, trendReason = block(ctx, in.Trend)
	r.firms, r.firmsReason = block(ctx, in.Companies)
	r.account, r.accountReason = block(ctx, in.Account)
	ahead, comingReason = block(ctx, in.Coming)
	// a calendar that cannot be read leaves the closure out of the date line
	sessions, _ := block(ctx, in.Sessions)
	rising := r.macro.Treasury != nil && moveEffect(r.macro.Treasury.Change, treasuryMove) == effectHurt
	env := environment(r.macro, r.macroReason)
	vm := pageVM{
		Schema: schemaName, SchemaVersion: 1, RunID: runID, BuiltAt: in.Now.Format(timeLayout),
		Title: pageTitle, DateText: dateLine(in.Today, sessions),
		Summary: summary(r, env),
		Macro:   macroVM{Environment: env, Sectors: sectors(r.sectors, sectorsReason), Trend: trend(trendResult, trendReason)},
		Company: companyVM{Changes: changes(r.firms, in.Today, r.firmsReason), Nearest: nearest(r.firms, r.firmsReason)},
		Account: account(r.account, r.accountReason),
		Coming:  coming(ahead, in.Today, rising, comingReason),
		Data:    dataTimes(r),
	}
	return json.Marshal(vm)
}
