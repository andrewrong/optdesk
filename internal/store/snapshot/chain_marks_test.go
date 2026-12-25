package snapshot

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The production reader of the site is the conid reader; it must give the version marks of the chains in one query.
func TestConidDayReaderChainMarks(t *testing.T) {
	// covers: A6
	t.Parallel()
	d := func(s string) time.Time {
		x, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	db := &fakeDB{rows: [][]any{
		{int64(8), d("2026-11-05"), "m1"}, {int64(8), d("2026-11-06"), "m2"}, {int64(9), d("2026-11-06"), "m3"},
	}}
	marker, ok := newConidDays(nil, &dayReader{db: db}).(interface {
		ChainMarks(context.Context) (map[int64]map[contracts.Day]string, error)
	})
	if !ok {
		t.Fatal("the reader gives no chain marks")
	}
	got, err := marker.ChainMarks(t.Context())
	want := map[int64]map[contracts.Day]string{8: {"2026-11-05": "m1", "2026-11-06": "m2"}, 9: {"2026-11-06": "m3"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %v", got, err)
	}
	if !strings.Contains(db.selSQL, "rd.option_day_r1") || strings.Contains(db.selSQL, "option_eod") {
		t.Fatalf("query %s", db.selSQL)
	}
	db.selErr = errors.New("boom")
	if _, err := marker.ChainMarks(t.Context()); err == nil {
		t.Fatal("want the query error")
	}
}
