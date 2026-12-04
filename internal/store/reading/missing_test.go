package reading

import (
	"context"
	"testing"
	"time"
)

func TestMissingReadingsMapsRowsAndPassesSince(t *testing.T) {
	t.Parallel()
	db := newFake()
	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	db.rows[selectMissingSQL] = [][]any{{"market.iv30_own", "underlying", "SPY", day, 1}}
	got, err := (&readingStore{db: db}).MissingReadings(context.Background(), "2026-11-27")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "market.iv30_own" || got[0].Subject != "SPY" || got[0].Day != "2026-11-30" || got[0].Rev != 1 {
		t.Fatalf("got %+v, want the one SPY reading of 2026-11-30 at rev 1", got)
	}
	if from, _ := db.selArgs[0].(time.Time); !from.Equal(time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("since argument %v, want 2026-11-27", db.selArgs[0])
	}
	if _, err := (&readingStore{db: db}).MissingReadings(context.Background(), "nope"); err == nil {
		t.Fatal("a bad since day must fail")
	}
}
