package main

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// fakeView is a ReadingViewReader that answers rows (or err) for every read and counts Close calls and the
// DSN-free reads.
type fakeView struct {
	mu     sync.Mutex
	rows   []contracts.ReadingRecord
	err    error
	reads  int
	closed atomic.Int32
}

func (f *fakeView) set(rows ...contracts.ReadingRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows = rows
}

func (f *fakeView) WinnerReadings(context.Context, string, string, string, contracts.Day, contracts.Day) ([]contracts.ReadingRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return f.rows, f.err
}

func (f *fakeView) Close() error { f.closed.Add(1); return nil }

// viewRow is an ok decimal reading of day; dd "" leaves the parameter data_day out.
func viewRow(day, value, dd string) contracts.ReadingRecord {
	d, _ := time.Parse(dayLayout, day)
	r := contracts.ReadingRecord{Day: types.SerializableDate{Time: d}, State: "ok", Value: &value, Unit: "decimal", Rev: 1}
	if dd != "" {
		b, _ := json.Marshal([]map[string]any{{"param": "data_day", "value_num": nil, "value_tag": dd}})
		_ = json.Unmarshal(b, &r.Parameters)
	}
	return r
}

// oneRule is a rule set of one rule that fires on a value of at least 0.5.
