package liquidity_page

import (
	"fmt"
	"math"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// minRankWeeks is how many earlier weekly changes the window needs before a share is given.
const minRankWeeks = 4

func dayOf(t time.Time) contracts.Day { return contracts.Day(t.Format(dayLayout)) }

// Rank places the change of reserves of one week among the absolute weekly changes of the years before it.
type Rank struct {
	Day    contracts.Day // the Wednesday of the week
	Change float64       // change of WRBWFRBL over the week, in yi of dollars
	Years  int           // length of the window
	Weeks  int           // earlier weekly changes in the window
	Larger int           // of them, absolutely larger than Change
	Share  float64       // Larger / Weeks
}

// weeklyRank takes the change of reserves between the point on day and the point a week before, and counts the
// absolute weekly changes of the `years` years before it that are larger. The week itself is not in the sample.
// It reports false when day or the week before has no point or the window holds fewer than minRankWeeks changes.
func weeklyRank(reserves compute.Series, day contracts.Day, years int) (Rank, bool) {
	t, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return Rank{}, false
	}
	byDay := map[contracts.Day]float64{}
	for _, p := range reserves {
		byDay[p.Day] = p.Value
	}
	cur, ok1 := byDay[day]
	prev, ok2 := byDay[dayOf(t.AddDate(0, 0, -7))]
	if !ok1 || !ok2 {
		return Rank{}, false
	}
	r := Rank{Day: day, Change: cur - prev, Years: years}
	from := dayOf(t.AddDate(-years, 0, 0))
	for i := 1; i < len(reserves); i++ {
		a, b := reserves[i-1], reserves[i]
		if b.Day >= day || b.Day <= from || !oneWeekApart(a.Day, b.Day) {
			continue
		}
		r.Weeks++
		if math.Abs(b.Value-a.Value) > math.Abs(r.Change) {
			r.Larger++
		}
	}
	if r.Weeks < minRankWeeks {
		return Rank{}, false
	}
	r.Share = float64(r.Larger) / float64(r.Weeks)
	return r, true
}

func oneWeekApart(a, b contracts.Day) bool {
	ta, err1 := time.Parse(dayLayout, string(a))
	tb, err2 := time.Parse(dayLayout, string(b))
	return err1 == nil && err2 == nil && tb.Sub(ta) == 7*24*time.Hour
}

// Clause says the rank in plain words, to follow the sentence about the week's change: "; over the last 5 years
// ..." with its closing full stop.
func (r Rank) Clause() string {
	return fmt.Sprintf(zhSumQ2Rank, r.Years, percent0(r.Share))
}

// Sentence says the change of the week and its rank in plain words.
func (r Rank) Sentence() string {
	return fmt.Sprintf(zhRankHead, direction(r.Change), groupInt(math.Abs(r.Change))) +
		fmt.Sprintf(zhRankClause, r.Years, r.Weeks, percent0(r.Share)) + zhHeroEnd
}

// signed writes an amount in yi with a sign, rounded to a whole yi.
func signed(v float64) string {
	n := int64(math.Round(v))
	if n > 0 {
		return fmt.Sprintf("+%d", n)
	}
	return fmt.Sprintf("%d", n)
}

func percent0(share float64) string { return fmt.Sprintf("%d%%", int(math.Round(share*100))) }
