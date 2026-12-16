package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/mark"
)

// statementNotices runs buildNotices over a book whose alias c has only a statement, with the margin setting raw.
func statementNotices(t *testing.T, raw string) *noticesFixture {
	t.Helper()
	f := newNoticesFixture(t, noticesEnv(t))
	f.a.profile.Name = "real"
	writeBookText(t, f.a, bookText("m", "b", "m", "c")+"statement = [\"c\"]\n")
	prev := f.a.getenv
	f.a.getenv = func(k string) string {
		if k == marginSourcesEnv {
			return raw
		}
		return prev(k)
	}
	rd := siteReaders{cands: demoCandidates{}, noticeAccount: demoNoticeAccount{}}
	if _, err := buildNotices(t.Context(), f.a, noticesClock, "2026-11-05", rd); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestNoticesIncludeEstimateStatementAlias(t *testing.T) {
	t.Parallel()
	// covers: A1
	f := statementNotices(t, "c=estimate")
	if want := []string{"m", "b", "c"}; !reflect.DeepEqual(f.aliases, want) {
		t.Fatalf("aliases %v want %v", f.aliases, want)
	}
	if got := f.margin.sources["c"]; got != "estimate" {
		t.Fatalf("source of c = %q", got)
	}
}

func TestNoticesSkipCashStatementAlias(t *testing.T) {
	t.Parallel()
	f := statementNotices(t, "")
	if want := []string{"m", "b"}; !reflect.DeepEqual(f.aliases, want) {
		t.Fatalf("aliases %v want %v", f.aliases, want)
	}
}

type noMarks struct{}

func (noMarks) Marks(context.Context, string, string) ([]mark.PositionMark, error) { return nil, nil }

func TestNoticesMarginGetsMarkReader(t *testing.T) {
	t.Parallel()
	f := newNoticesFixture(t, noticesEnv(t))
	f.a.profile.Name = "real"
	rd := siteReaders{cands: demoCandidates{}, noticeAccount: demoNoticeAccount{}, marks: noMarks{}}
	if _, err := buildNotices(t.Context(), f.a, noticesClock, "2026-11-05", rd); err != nil {
		t.Fatal(err)
	}
	if f.margin.marks != (noMarks{}) {
		t.Fatalf("marks %v", f.margin.marks)
	}
}
