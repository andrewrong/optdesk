package today_page_test

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/atombender/go-jsonschema/pkg/types"
)

// The date line gives the weekday and, on a day without trading, when trading resumes.
func TestTodayDateLine(t *testing.T) {
	t.Parallel()
	day := func(d int, open bool) contracts.SessionDay {
		at := time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC)
		return contracts.SessionDay{SessionDay: types.SerializableDate{Time: at}, IsSession: open}
	}
	cases := map[string]struct {
		days []contracts.SessionDay
		want string
	}{
		"closed":      {[]contracts.SessionDay{day(25, false), day(26, false), day(28, true)}, "12 月 25 日 周五 · 美股休市，12 月 28 日开盘"},
		"open":        {[]contracts.SessionDay{day(25, true), day(28, true)}, "12 月 25 日 周五"},
		"no calendar": {nil, "12 月 25 日 周五"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := fullInput()
			in.Sessions = func(context.Context) ([]contracts.SessionDay, error) { return c.days, nil }
			if got := build(t, in).DateText; got != c.want {
				t.Fatalf("date_text %q, want %q", got, c.want)
			}
		})
	}
}
