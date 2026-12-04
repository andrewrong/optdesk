package ops

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

type unmarker interface {
	UnmarkPresent(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) error
}

func TestUnmarkPresentDeletesTheMark(t *testing.T) {
	t.Parallel()
	f := &fakeDB{}
	l := &ledger{db: f}
	k := contracts.ExpectedKey{DatasetID: "account.capture", SubjectKey: "flex"}
	un, ok := any(l).(unmarker)
	if !ok {
		t.Fatal("the ledger cannot take a mark back")
	}
	if err := un.UnmarkPresent(context.Background(), "2026-12-02", k); err != nil {
		t.Fatal(err)
	}
	if len(f.execSQL) != 1 || !strings.Contains(f.execSQL[0], "DELETE FROM ops.capture_present") {
		t.Fatalf("statements = %v, want one delete of the mark", f.execSQL)
	}
	if got := f.execArgs[0]; len(got) != 3 || got[1] != "account.capture" || got[2] != "flex" ||
		got[0] != time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC) {
		t.Fatalf("args = %v", got)
	}
}
