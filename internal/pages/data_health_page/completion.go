package data_health_page

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// The completion block says whether the data of today is complete: one row for each of six categories of the jobs,
// and only the items that are not finished.

// The levels of a category and of the block.
const (
	LevelOK   = "ok"
	LevelWarn = "warn"
	LevelDown = "down"
)

// WorkItems reads the work ledger for the completion block: the open items, those given up, and those confirmed
// without data whose day is not before since.
type WorkItems interface {
	Unfinished(ctx context.Context, since contracts.Day) ([]workitemapi.Item, error)
	// Recorded returns the keys of the items of every state whose day is not before since.
	Recorded(ctx context.Context, since contracts.Day) ([]workitemapi.Key, error)
}

// Completion is the block and, for a retry, the items confirmed without data, which the block does not list.
type Completion struct {
	Block     CompletionVM
	Confirmed []OpenItem
}

// CompletionVM is the block of the page.
type CompletionVM struct {
	Total       int          `json:"total"`
	Done        int          `json:"done"`
	Level       string       `json:"level"`
	Headline    string       `json:"headline"`
	Categories  []CategoryVM `json:"categories"`
	RepeatPulls int          `json:"repeat_pulls"`
	// Updated is the build time in the owner's zone, as the page prints it.
	Updated string `json:"updated"`
}

// CategoryVM is one category: its jobs, the level of the newest session days and the items not finished.
type CategoryVM struct {
	Key   string     `json:"key"`
	Name  string     `json:"name"`
	Total int        `json:"total"`
	Done  int        `json:"done"`
	Level string     `json:"level"`
	Days  []DayLevel `json:"days"`
	Note  string     `json:"note"`
	Open  []OpenItem `json:"open"`
}

// DayLevel is the level of a category on one session day.
type DayLevel struct {
	Day   contracts.Day `json:"day"`
	Level string        `json:"level"`
}

// OpenItem is one item that is not finished. Job, Subject and Day name it in a retry.
type OpenItem struct {
	Job     string        `json:"job"`
	Subject string        `json:"subject"`
	Day     contracts.Day `json:"day"`
	Name    string        `json:"name"`
	// Count is the number of items the row stands for: 1, or those the ledger counts without naming.
	Count     int    `json:"count"`
	Reason    string `json:"reason"`
	Attempts  int    `json:"attempts"`
	NextTry   string `json:"next_try"`
	Retryable bool   `json:"retryable"`
	WhyNot    string `json:"why_not"`
	// RunDay is the day a retry asks the job for.
	RunDay contracts.Day `json:"-"`
	level  string
	// waiting marks an item the source has not given yet: it is listed and not counted as unfinished.
	waiting bool
}

// category is one of the six rows of the block and the jobs of it, by job id.
type category struct {
	key, name string
	jobs      []string
}

// categories are the six rows in their fixed order. A job of a second market is found by its id without the market
// suffix; a job no row names is a computation.
var categories = []category{
	{"prices", zhCatPrices, []string{"bars_refresh", "spot_refresh_us", "spot_refresh_jp", "fx_refresh", "fx_intraday",
		"underlying_resolve"}},
	{keyOptions, zhCatOptions, []string{"option_eod", "option_eod_index", "quote_snapshot", "iv_history", "option_open",
		"option_open_plan", "option_open_resolve", "option_open_resolve_gap", "option_list_preopen", "option_list_zone"}},
	{"macro", zhCatMacro, []string{"fred_series", "macro_events"}},
	{"filings", zhCatFilings, []string{"fundamentals", "earnings_refresh", "dividend_capture", "master_filings",
		"calendar_refresh", "calendar_hours_us", "calendar_hours_jp"}},
	{"account", zhCatAccount, []string{"account_capture", "statement_capture", "position_marks", "option_ledger"}},
	{keyCompute, zhCatCompute, []string{"compute_figures", "option_candidates", "book_risk", "data_check", "recon_bars"}},
}

const (
	keyCompute = "compute"
	keyOptions = "options"
)

// categoryKey is the category of the job id.
func categoryKey(id string) string {
	for _, name := range []string{id, strings.TrimSuffix(id, jpSuffix)} {
		for _, c := range categories {
			if slices.Contains(c.jobs, name) {
				return c.key
			}
		}
	}
	return keyCompute
}

// jpSuffix ends the id of the Tokyo instance of a job.
const jpSuffix = "_jp"

// CompletionOf reads the ledger, the plan and the run records; nil without one of them.
func CompletionOf(ctx context.Context, in Input) (*Completion, error) {
	if in.Work == nil || in.Cov == nil || in.OptionOpen == nil {
		return nil, nil
	}
	r, err := readCompletion(ctx, in)
	if err != nil {
		return nil, err
	}
	out := &Completion{Confirmed: r.confirmed, Block: CompletionVM{Total: len(in.Jobs), Categories: []CategoryVM{}}}
	open := 0
	for _, c := range categories {
		row := CategoryVM{Key: c.key, Name: c.name, Level: LevelOK, Days: r.dayLevels(c.key), Open: []OpenItem{}, Note: zhNoteDone}
		unfinished, count := map[string]bool{}, 0
		for _, it := range r.open {
			if categoryKey(it.Job) == c.key {
				row.Open = append(row.Open, it)
				if it.waiting {
					continue
				}
				row.Level = worse(row.Level, it.level)
				count += it.Count
				unfinished[it.Job] = true
			}
		}
		for _, j := range in.Jobs {
			if categoryKey(j.ID) != c.key {
				continue
			}
			row.Total++
			if !unfinished[j.ID] {
				row.Done++
			}
		}
		if count > 0 {
			row.Note = fmt.Sprintf(zhNoteOpen, count)
		}
		open += count
		out.Block.Done += row.Done
		out.Block.Categories = append(out.Block.Categories, row)
	}
	slices.SortStableFunc(out.Block.Categories, func(a, b CategoryVM) int { return rank(b.Level) - rank(a.Level) })
	out.Block.Level = out.Block.Categories[0].Level
	out.Block.Headline = zhHeadlineDone
	if open > 0 {
		out.Block.Headline = fmt.Sprintf(zhHeadlineOpen, open)
	}
	out.Block.RepeatPulls = r.repeatPulls
	out.Block.Updated = in.ownerTime(in.Now)
	return out, nil
}

// rank orders the levels, the worst highest.
func rank(level string) int {
	switch level {
	case LevelDown:
		return 2
	case LevelWarn:
		return 1
	}
	return 0
}

func worse(a, b string) string {
	if rank(b) > rank(a) {
		return b
	}
	return a
}
