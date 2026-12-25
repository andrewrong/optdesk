// Package masterbook joins the list of 13F managers with their filings: for every manager and report period it picks
// the CIK of the manager's chain, says whether the holdings are there, and computes the quarter with a
// masterchangeapi.Func. It is pure: no I/O and no clock.
package masterbook

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// Link is one CIK of a manager's chain and the report periods it covers, both ends inclusive; an empty end is open.
// NameMatch is a word the filer name on the cover must hold, in any case. ManagerPrefix, when set, says that only
// the rows of the included managers whose name starts with it are the manager's.
type Link struct {
	CIK           string
	From, To      contracts.Day
	NameMatch     string
	ManagerPrefix string
}

// Manager is one manager of the list.
type Manager struct {
	Slug           string
	Chain          []Link
	ExcludedCUSIPs []string
}

// IncludedManager is one other included manager of a filing; rows refer to Seq.
type IncludedManager struct {
	Seq  int
	Name string
}

// Row is one holding row as filed; OtherManagers are Seq numbers.
type Row struct {
	masterchangeapi.Row
	OtherManagers []int
}

// Filing is one filing as filed.
type Filing struct {
	CIK           string
	Accession     string
	Form          string
	Period        contracts.Day
	AcceptedAt    time.Time
	AmendmentType string
	ManagerName   string
	Managers      []IncludedManager
	Rows          []Row
}

// Input is the list, the filings of its CIKs and the day the books are made.
type Input struct {
	Managers []Manager
	Filings  []Filing
	Today    contracts.Day
}

// Status says whether the holdings of a quarter are there.
type Status string

// The statuses.
const (
	StatusFiled        Status = "filed"
	StatusMissing      Status = "missing"
	StatusNoticeOnly   Status = "notice_only"
	StatusNameMismatch Status = "name_mismatch"
	StatusNotYet       Status = "not_yet"
)

// Quarter is one report period of one manager. CIK is the one of the chain that covers the period, "" for none.
// Accessions are the filings read for it, ScaledAccessions those of them whose values were filed in thousands of
// dollars and turned into dollars. Result is nil unless Status is StatusFiled.
type Quarter struct {
	Period           contracts.Day
	CIK              string
	Status           Status
	Accessions       []string
	ScaledAccessions []string
	Result           *masterchangeapi.QuarterResult
}

// Book is the quarters of one manager, oldest first.
type Book struct {
	Slug     string
	Quarters []Quarter
}

// firstPeriod is the first report period of a book (2023Q4).
var firstPeriod = time.Date(2023, 12, 31, 0, 0, 0, 0, time.UTC)

// Build makes one Book for each manager of the list, in list order.
func Build(in Input, p masterchangeapi.Params, change masterchangeapi.Func) ([]Book, error) {
	periods, err := periodsUntil(in.Today)
	if err != nil {
		return nil, err
	}
	byKey := map[filingKey][]Filing{}
	for _, f := range in.Filings {
		k := filingKey{f.CIK, f.Period}
		byKey[k] = append(byKey[k], f)
	}
	var books []Book
	for _, m := range in.Managers {
		book, err := buildBook(m, in.Today, periods, byKey, p, change)
		if err != nil {
			return nil, fmt.Errorf("masterbook: manager %q: %w", m.Slug, err)
		}
		books = append(books, book)
	}
	return books, nil
}

type filingKey struct {
	cik    string
	period contracts.Day
}

func buildBook(m Manager, today contracts.Day, periods []contracts.Day, byKey map[filingKey][]Filing, p masterchangeapi.Params,
	change masterchangeapi.Func) (Book, error) {
	book := Book{Slug: m.Slug}
	in := masterchangeapi.Input{ExcludedCUSIPs: m.ExcludedCUSIPs}
	before := "" // the CIK of the quarter before
	for _, period := range periods {
		link := linkOf(m.Chain, period)
		q := Quarter{Period: period, CIK: link.CIK, Status: StatusFiled}
		cq := masterchangeapi.Quarter{Period: period, EntityChanged: before != "" && link.CIK != before}
		before = link.CIK
		filings := byKey[filingKey{link.CIK, period}]
		for _, f := range filings {
			q.Accessions = append(q.Accessions, f.Accession)
		}
		if holdOwnName(filings, link) {
			thousands := unitsOf(filings)
			for i, f := range filings {
				out := asFiled(f, link.ManagerPrefix)
				if thousands[i] {
					toDollars(out.Rows)
					if len(out.Rows) > 0 {
						q.ScaledAccessions = append(q.ScaledAccessions, f.Accession)
					}
				}
				cq.Filings = append(cq.Filings, out)
			}
		} else {
			q.Status = StatusNameMismatch
		}
		book.Quarters = append(book.Quarters, q)
		in.Quarters = append(in.Quarters, cq)
	}
	result, err := change(in, p)
	if err != nil {
		return Book{}, err
	}
	// The rules know which filings make a list of holdings.
	for i := range book.Quarters {
		q := &book.Quarters[i]
		switch {
		case q.Status == StatusNameMismatch:
		case result.Quarters[i].Status != masterchangeapi.StatusMissing:
			q.Result = &result.Quarters[i]
		case slices.ContainsFunc(in.Quarters[i].Filings, isNotice):
			q.Status = StatusNoticeOnly
		case today <= deadline(q.Period):
			q.Status = StatusNotYet
		default:
			q.Status = StatusMissing
		}
	}
	return book, nil
}

// holdOwnName reports whether the filings are the manager's by name: every cover holds the link's word, and when the
// link has a prefix and there are holding rows, some of them are under that name.
func holdOwnName(filings []Filing, link Link) bool {
	rows, own := 0, 0
	for _, f := range filings {
		if !strings.Contains(strings.ToUpper(f.ManagerName), strings.ToUpper(link.NameMatch)) {
			return false
		}
		rows += len(f.Rows)
		own += len(asFiled(f, link.ManagerPrefix).Rows)
	}
	return rows == 0 || own > 0
}

// deadline is the last day to file for the period: 45 days after it, moved past a weekend and past Washington's
// Birthday (the third Monday of February), the one holiday that such a day can meet.
func deadline(period contracts.Day) contracts.Day {
	day, err := time.Parse(time.DateOnly, string(period))
	if err != nil {
		return "" // periods are made by periodsUntil
	}
	day = day.AddDate(0, 0, 45)
	holiday := func(d time.Time) bool {
		return d.Month() == time.February && d.Weekday() == time.Monday && d.Day() >= 15 && d.Day() <= 21
	}
	for day.Weekday() == time.Saturday || day.Weekday() == time.Sunday || holiday(day) {
		day = day.AddDate(0, 0, 1)
	}
	return contracts.Day(day.Format(time.DateOnly))
}

// linkOf is the link of the chain that covers the period, the zero Link for none.
func linkOf(chain []Link, period contracts.Day) Link {
	for _, l := range chain {
		if (l.From == "" || period >= l.From) && (l.To == "" || period <= l.To) {
			return l
		}
	}
	return Link{}
}

// isNotice reports a 13F-NT: it says that others report the holdings, and holds none.
func isNotice(f masterchangeapi.Filing) bool { return f.Form == "13F-NT" || f.Form == "13F-NT/A" }

// asFiled is the filing in the form of the change rules, with the rows that are the manager's.
func asFiled(f Filing, prefix string) masterchangeapi.Filing {
	out := masterchangeapi.Filing{Accession: f.Accession, Form: f.Form, AcceptedAt: f.AcceptedAt,
		AmendmentType: f.AmendmentType}
	named := map[int]bool{}
	for _, m := range f.Managers {
		named[m.Seq] = strings.HasPrefix(strings.ToUpper(m.Name), strings.ToUpper(prefix))
	}
	for _, r := range f.Rows {
		if prefix == "" || slices.ContainsFunc(r.OtherManagers, func(seq int) bool { return named[seq] }) {
			out.Rows = append(out.Rows, r.Row)
		}
	}
	return out
}

// periodsUntil lists the quarter ends from 2023Q4 to the last one before today, the one still open for filing included.
func periodsUntil(today contracts.Day) ([]contracts.Day, error) {
	now, err := time.Parse(time.DateOnly, string(today))
	if err != nil {
		return nil, fmt.Errorf("masterbook: today %q is not a day", today)
	}
	var out []contracts.Day
	for end := firstPeriod; end.Before(now); end = nextQuarterEnd(end) {
		out = append(out, contracts.Day(end.Format(time.DateOnly)))
	}
	return out, nil
}

// nextQuarterEnd is the last day of the quarter after the one that ends on end.
func nextQuarterEnd(end time.Time) time.Time {
	return time.Date(end.Year(), end.Month()+4, 0, 0, 0, 0, 0, time.UTC)
}
