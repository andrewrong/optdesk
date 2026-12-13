package shared

import (
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Weekly says, once per ISO week and key, that the weekly con_id recheck of the key is due. It keeps the weeks it
// has answered in memory, so a restarted job asks again once.
type Weekly struct {
	mu   sync.Mutex
	done map[string]string
}

// Due reports true the first time it is asked for key in the ISO week of day, and false afterwards in that week.
// A day that is not YYYY-MM-DD is always due.
func (w *Weekly) Due(key string, day contracts.Day) bool {
	d, err := time.Parse("2006-01-02", string(day))
	if err != nil {
		return true
	}
	year, week := d.ISOWeek()
	tag := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, (week-1)*7).Format("2006-01-02")
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done == nil {
		w.done = map[string]string{}
	}
	if w.done[key] == tag {
		return false
	}
	w.done[key] = tag
	return true
}
