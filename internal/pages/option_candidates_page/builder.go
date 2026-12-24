package option_candidates_page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

type sourceTime struct {
	Source   string `json:"source"`
	DataTime string `json:"data_time"`
}

type staleLabel struct {
	DataTime string `json:"data_time"`
	IsStale  bool   `json:"is_stale"`
	Text     string `json:"text"`
}

// headLabels are the words of the page head and the text of the run status.
type headLabels struct {
	DataDay       string `json:"data_day"`
	RunStatus     string `json:"run_status"`
	RunStatusText string `json:"run_status_text"`
	RuleVersion   string `json:"rule_version"`
}

type viewModel struct {
	Schema        string       `json:"schema"`
	SchemaVersion int          `json:"schema_version"`
	RunID         string       `json:"run_id"`
	BuildID       string       `json:"build_id"`
	Scope         string       `json:"scope"`
	GeneratedAt   string       `json:"generated_at"`
	DataTimes     []sourceTime `json:"data_times"`
	RunStatus     string       `json:"run_status"`
	Stale         *staleLabel  `json:"stale"`
	Title         string       `json:"title"`
	Subtitle      string       `json:"subtitle"`
	Notes         []string     `json:"notes"`
	Gaps          []gap        `json:"gaps"`
	ChainDay      *string      `json:"chain_day"`
	ComputedAt    *string      `json:"computed_at"`
	RuleVersion   *string      `json:"rule_version"`
	HeadLabels    headLabels   `json:"head_labels"`
	// SourceCounts is omitted without stored rows.
	SourceCounts *sourceCounts `json:"source_counts,omitempty"`
	EstimateNote string        `json:"estimate_note"`
	Groups       []group       `json:"groups"`
	// ShortPutList is the grouped short list, omitted without a Shortlist reader or short-put rows.
	ShortPutList *shortListView `json:"short_put_list,omitempty"`
	// ShortPutTiers is the tier view of the short-put rows, null without a Tiers judge or rows.
	ShortPutTiers *tiersView `json:"short_put_tiers"`
	// ShortPutListJPY and ShortPutTiersJPY are the same views of the yen group (candidates-jp.md Decision 24),
	// omitted without yen rows.
	ShortPutListJPY  *shortListView `json:"short_put_list_jpy,omitempty"`
	ShortPutTiersJPY *tiersView     `json:"short_put_tiers_jpy,omitempty"`
	// DefaultTab is the tab the page opens: "short_put:JPY" on a Tokyo weekday before 15:30 (page zone), else "short_put".
	DefaultTab string `json:"default_tab"`
	// CompanyView is set on the one-company page (Config.Company) and says whose rows it lists; omitted otherwise.
	CompanyView *singleCompanyView `json:"company_view,omitempty"`
}

// Build returns the page.option_candidates_page.v2 JSON for day: the stored rows of each kind
// from c.Candidates, found by the lookback of Decision 3. The two figures of the short-put rows come
// from c.Figures, with the cash rate read from the series reader once per group; the rest is stored
// text. generatedAt is written in c.Zone. A reader error is an error of Build.
func Build(ctx context.Context, c Config, series store.SeriesReader, day contracts.Day, generatedAt time.Time) ([]byte, error) {
	vm, err := buildModel(ctx, c, series, day, generatedAt)
	if err != nil {
		return nil, err
	}
	p := pageV2Of(vm)
	p.Recaptures = recapturesOf(ctx, c)
	p.ScanProgress = scanProgressOf(ctx, c)
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return annotateYen(ctx, c, b, tokyoDay(generatedAt))
}

// buildModel is the view model of the page in the v1 shape (page.option_candidates_page.v1, schema_version 1);
// Build sends it in the v2 shape (pageV2Of).
func buildModel(ctx context.Context, c Config, series store.SeriesReader, day contracts.Day, generatedAt time.Time) (viewModel, error) {
	if c.Zone == nil {
		return viewModel{}, errors.New("option_candidates_page: nil zone")
	}
	for name, v := range map[string]string{"run_id": c.RunID, "build_id": c.BuildID, "scope": c.Scope} {
		if !idPattern.MatchString(v) {
			return viewModel{}, fmt.Errorf("option_candidates_page: bad %s %q", name, v)
		}
	}
	if _, err := daysBack(day, 0); err != nil {
		return viewModel{}, fmt.Errorf("option_candidates_page: bad day %q: %w", day, err)
	}
	vm := viewModel{
		Schema: "option_candidates_page", SchemaVersion: 1,
		RunID: c.RunID, BuildID: c.BuildID, Scope: c.Scope,
		GeneratedAt: generatedAt.In(c.Zone).Format(timeLayout),
		DataTimes:   []sourceTime{}, RunStatus: "ok", Title: pageTitle, Subtitle: zhSubtitle,
		Notes: []string{jpNote}, Gaps: []gap{}, EstimateNote: estimateNote,
		Groups: make([]group, 0, len(groupSpecs)),
	}
	var chainDay contracts.Day
	var stale staleDays
	var first *store.Candidate
	tally := newMarkTally()
	if c.Candidates == nil {
		vm.noReader()
	} else {
		specs := specsOf(c)
		reads, err := readGroups(ctx, c, series, specs, day, generatedAt)
		if err != nil {
			return viewModel{}, err
		}
		view := companyViewOf(c, reads)
		if c.Company != "" && view == nil {
			vm.Gaps = append(vm.Gaps, mkGap("unknown_company", gapUnknownCompany))
		}
		vm.CompanyView = view
		for i, s := range specs {
			bday := buildDayOf(s, day, generatedAt)
			gr := reads[i]
			gd, rows := gr.day, gr.rows
			tally.add(gr.cur, rows)
			if len(rows) == 0 {
				g := gapGroup(s, mkGap("no_rows", gapNoRows))
				g.NameOutcomes = gr.outcomes
				vm.Groups = append(vm.Groups, g)
				continue
			}
			firstRow := rows[0]
			rows, dist := visibleRows(ctx, c, s, rows, view)
			gr.rows = rows
			g, err := buildJudgedGroup(ctx, c, s, &gr, expectedDayOf(ctx, c, s, bday, generatedAt), generatedAt)
			if err != nil {
				return viewModel{}, err
			}
			g.NameOutcomes = gr.outcomes
			vm.Groups = append(vm.Groups, g)
			if err := fillShortPut(ctx, c, &vm, s, gr, dist, bday, generatedAt); err != nil {
				return viewModel{}, err
			}
			vm.Notes = withTrialNote(vm.Notes, g)
			if gd > chainDay {
				chainDay, first = gd, &firstRow
			}
			if g.Stale {
				stale.add(s, gd)
			}
		}
		if chainDay == "" {
			vm.Gaps = append(vm.Gaps, mkGap("no_run", gapNoRun))
		}
	}
	vm.DefaultTab = defaultTabOf(c, generatedAt)
	vm.fillCounts(tally)
	if chainDay != "" {
		if err := fillRun(&vm, c.Zone, chainDay, first, stale); err != nil {
			return viewModel{}, err
		}
	}
	vm.fillStatus()
	return vm, nil
}

// buildJudgedGroup judges the visible rows of a short-put group once (gr.judged) and builds the group with the
// funds column of that answer.
func buildJudgedGroup(ctx context.Context, c Config, s groupSpec, gr *groupRead, bday contracts.Day, at time.Time) (group, error) {
	if s.kind == kindShortPut {
		var err error
		if gr.judged, err = judgeGroup(ctx, c, *gr, at); err != nil {
			return group{}, err
		}
	}
	g := buildGroup(s, gr.day, bday, gr.rows, c.Figures, gr.rate, gr.ev)
	applyFunds(&g, gr.rows, gr.judged)
	return g, nil
}

// readGroups reads every group of specs, each for the build day of its market.
func readGroups(ctx context.Context, c Config, series store.SeriesReader, specs []groupSpec, day contracts.Day, at time.Time) ([]groupRead, error) {
	reads := make([]groupRead, len(specs))
	for i, s := range specs {
		gr, err := readGroupWithOutcomes(ctx, c, series, s, buildDayOf(s, day, at))
		if err != nil {
			return nil, err
		}
		reads[i] = gr
	}
	return reads, nil
}

// visibleRows are the rows of a group the page lists: with a one-company view only that company's rows, all of
// them; else the short puts the distance rule leaves, whose counts of hidden rows come back in dist.
func visibleRows(ctx context.Context, c Config, s groupSpec, rows []store.Candidate, view *singleCompanyView) ([]store.Candidate, putDistanceResult) {
	if view != nil {
		return rowsOfCompany(rows, view.Key), putDistanceResult{}
	}
	if s.kind != kindShortPut {
		return rows, putDistanceResult{}
	}
	// The rows the distance rule hides are not written to the page; their counts are (R-optdesk-248).
	dist := filterPuts(ctx, c, rows, s.currency)
	return dist.rows, dist
}

// fillStatus sets the run status and the head words from the groups: partial when any group is a gap.
func (vm *viewModel) fillStatus() {
	for _, g := range vm.Groups {
		if g.Gap != nil {
			vm.RunStatus = "partial"
		}
	}
	vm.HeadLabels = headLabels{DataDay: zhHeadDataDay, RunStatus: zhHeadRunStatus, RunStatusText: zhRunStatusOK, RuleVersion: zhHeadRuleVer}
	if vm.RunStatus == "partial" {
		vm.HeadLabels.RunStatusText = zhRunStatusPart
	}
}

// noReader is the page of a nil Candidates reader: every group a gap.
func (vm *viewModel) noReader() {
	for _, s := range groupSpecs {
		vm.Groups = append(vm.Groups, gapGroup(s, mkGap("no_reader", gapNoReader)))
	}
	vm.Gaps = append(vm.Gaps, mkGap("no_reader", gapNoReader))
}

// buildDayOf is the day a group is read for: the build day, and for the yen group the Tokyo date of the build time.
func buildDayOf(s groupSpec, day contracts.Day, at time.Time) contracts.Day {
	if s.currency == currencyJPY {
		return tokyoDay(at)
	}
	return day
}

// groupRead is what one group read: its day, rows with their display names, the cash rate of the day, the
// tickers of the names and, for the short-put kind, the evidence of its ok rows.
type groupRead struct {
	day     contracts.Day
	rows    []store.Candidate
	cur     string // the currency of the rows: "" for the US groups, JPY for the yen group
	rate    rateRead
	ev      evidenceSet
	tickers map[int]string
	// outcomes are the name outcomes of the yen group (nameoutcome.go); nil for every other group.
	outcomes []nameOutcome
	// all are the stored rows of the group before any is hidden.
	all []store.Candidate
	// judged is the tier answer of the visible rows of a short-put group; nil without a Tierer or rows.
	judged *judged
}

// specsOf are the groups in page order: the yen short-put group follows the US one when a yen reader is set.
func specsOf(c Config) []groupSpec {
	out := make([]groupSpec, 0, len(groupSpecs)+1)
	for _, s := range groupSpecs {
		out = append(out, s)
		if s.kind == kindShortPut && c.CandCur != nil {
			out = append(out, jpSpec)
		}
	}
	return out
}

// readGroup reads the rows of one group with their display names, the cash rate of the group's day and,
// for the short-put kind, the evidence of its ok rows (the stored main table); the tier view asks for the
// evidence of its own rows. day is the build day of the group's market.
func readGroup(ctx context.Context, c Config, series store.SeriesReader, s groupSpec, day contracts.Day) (groupRead, error) {
	gd, rows, err := readKind(ctx, c, s.kind, s.currency, day)
	if err != nil || len(rows) == 0 {
		return groupRead{day: gd, cur: s.currency}, err
	}
	tickers, err := tickersOf(ctx, c.Names, rows)
	if err != nil {
		return groupRead{day: gd, cur: s.currency}, err
	}
	rows = namedRows(rows, tickers)
	rate, err := readRate(ctx, series, gd)
	gr := groupRead{day: gd, rows: rows, all: rows, rate: rate, tickers: tickers, cur: s.currency}
	if err != nil || s.kind != kindShortPut {
		return gr, err
	}
	var ok []store.Candidate
	for _, r := range rows {
		if r.Status == "ok" {
			ok = append(ok, r)
		}
	}
	gr.ev, err = evidenceOf(ctx, inputsOf(c, s.currency), tickers, gd, rate, ok)
	return gr, err
}

// fillShortPut writes the tier view and then the short list of a short-put group, into the US properties or,
// for the yen group, the yen ones; any other kind leaves vm as it is.
func fillShortPut(ctx context.Context, c Config, vm *viewModel, s groupSpec, gr groupRead, dist putDistanceResult, day contracts.Day, at time.Time) error {
	if s.kind != kindShortPut {
		// Any other kind leaves vm as it is: the lists and tier views an earlier group wrote stay.
		return nil
	}
	tiers, err := buildTiers(ctx, c, gr, day, at)
	if err != nil {
		return err
	}
	dist.apply(tiers)
	setAllURLs(tiers)
	list, err := shortListOfKind(c, s.kind, gr, tiers)
	if err != nil {
		return err
	}
	tiers.setRange(list)
	if s.currency == currencyJPY {
		vm.ShortPutTiersJPY, vm.ShortPutListJPY = tiers, list
	} else {
		vm.ShortPutTiers, vm.ShortPutList = tiers, list
	}
	return nil
}

// fillRun writes the fields that exist only when some group has rows.
func fillRun(vm *viewModel, zone *time.Location, chainDay contracts.Day, first *store.Candidate, stale staleDays) error {
	cd := string(chainDay)
	vm.ChainDay = &cd
	at, err := midnight(chainDay, zone)
	if err != nil {
		return fmt.Errorf("option_candidates_page: bad chain day %q: %w", chainDay, err)
	}
	vm.DataTimes = append(vm.DataTimes, sourceTime{Source: "option_candidate", DataTime: at})
	if first.RuleVersion != "" {
		vm.RuleVersion = &first.RuleVersion
	}
	if !first.ComputedAt.IsZero() {
		ca := first.ComputedAt.In(zone).Format(timeLayout)
		vm.ComputedAt = &ca
	}
	if oldestStale := stale.oldest; oldestStale != "" {
		st, err := midnight(oldestStale, zone)
		if err != nil {
			return fmt.Errorf("option_candidates_page: bad day %q: %w", oldestStale, err)
		}
		vm.Stale = &staleLabel{DataTime: st, IsStale: true, Text: staleNotice(stale.us, stale.jp)}
	}
	return nil
}

// withTrialNote adds the trial-rate sentence once a short-put group shows the evidence columns.
func withTrialNote(notes []string, g group) []string {
	if g.Kind == kindShortPut && g.Main != nil && g.Currency == nil {
		return append(notes, trialRateNote)
	}
	return notes
}

// staleTextOf names each stale market with its own latest row day; a market that is not stale (empty day) is left out.
func staleNotice(us, jp contracts.Day) string {
	var parts []string
	if us != "" {
		parts = append(parts, marketUS+staleTextMid+string(us)+staleTextTail)
	}
	if jp != "" {
		parts = append(parts, marketJP+staleTextMid+string(jp)+staleTextTail)
	}
	return strings.Join(parts, staleTextSep)
}

// staleDays collects the stale groups: the latest row day of each market and the oldest day of all.
type staleDays struct{ us, jp, oldest contracts.Day }

func (s *staleDays) add(spec groupSpec, day contracts.Day) {
	if s.oldest == "" || day < s.oldest {
		s.oldest = day
	}
	if spec.currency == "" && day > s.us {
		s.us = day
	}
	if spec.currency != "" && day > s.jp {
		s.jp = day
	}
}
