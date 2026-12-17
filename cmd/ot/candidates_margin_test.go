package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/store"
)

// covers: A6
func TestCandidatesWireMarginSources(t *testing.T) {
	t.Parallel()
	f := newNoticesFixture(t, noticesEnv(t))
	f.a.profile.Name = "real"
	f.a.deps = newDeps()
	f.a.profile.Zone = time.UTC
	writeBookText(t, f.a, bookText("m", "b", "m", "c")+"statement = [\"c\"]\n")
	prev := f.a.getenv
	f.a.getenv = func(k string) string {
		if k == marginSourcesEnv {
			return "b=estimate"
		}
		return prev(k)
	}
	var got candidateReaders
	f.a.deps.optionCandidatesPage = func(_ *time.Location, _, _, _ string, r candidateReaders) pages.Page {
		got = r
		return pages.Page{Meta: pages.Meta{Name: candidatesName}, Build: func(context.Context, store.SeriesReader, contracts.Day, time.Time) ([]byte, error) {
			return []byte(`{}`), nil
		}}
	}
	rd := siteReaders{marks: noMarks{}}
	if _, err := buildCandidates(t.Context(), f.a, noticesClock, "2026-11-05", rd); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"m": "real", "b": "estimate", "c": "cash"}
	if len(got.MarginSources) != len(want) {
		t.Fatalf("MarginSources = %v, want %v", got.MarginSources, want)
	}
	for k, v := range want {
		if got.MarginSources[k] != v {
			t.Errorf("source of %s = %q, want %q", k, got.MarginSources[k], v)
		}
	}
	if got.Notices == nil {
		t.Error("no notices rule passed")
	}
	if got.NoticeParams.UsageWarn != "0.50" || got.NoticeParams.UsageAct != "0.70" {
		t.Errorf("params are not the ones of the notices page: %+v", got.NoticeParams)
	}
	if got.Marks == nil {
		t.Error("the mark reader of the site is not passed")
	}
}
