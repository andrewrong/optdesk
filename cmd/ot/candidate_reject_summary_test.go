package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/andrewrong/optdesk/internal/store"
)

// okThenStale writes an ok run and then a stale run of one contract per underlying, so every underlying is kept.
func okThenStale(t *testing.T, r *guardRig, uls ...int) {
	t.Helper()
	var ok, stale []store.Candidate
	for _, ul := range uls {
		ok = append(ok, crow(ul, ul*10, "", "run1", guardAt(0)))
		stale = append(stale, crow(ul, ul*10, "stale_quote", "run2", guardAt(6)))
	}
	r.write(t, ok...)
	r.write(t, stale...)
}

// linesWith is the lines of the message that name the symbol.
func linesWith(text, symbol string) []string {
	var out []string
	for l := range strings.SplitSeq(text, "\n") {
		if strings.Contains(l, " "+symbol+"：") {
			out = append(out, l)
		}
	}
	return out
}

// covers: A1
func TestRejectSummaryOneMessage(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	okThenStale(t, r, 1, 2, 3)
	texts := r.sender.Texts()
	if len(texts) != 1 {
		t.Fatalf("sends %d, want 1: %q", len(texts), texts)
	}
	if head, _, _ := strings.Cut(texts[0], "\n"); head != "候选结果被保留 3 只（已沿用原有结果）：" {
		t.Errorf("header %q", head)
	}
	for _, sym := range []string{"U1", "U2", "U3"} {
		want := "美股 " + sym + "：新一轮 ok 0 条（原 1 条），主要原因 stale_quote，沿用 2026-12-08"
		if got := linesWith(texts[0], sym); len(got) != 1 || got[0] != want {
			t.Errorf("lines of %s: %q, want %q", sym, got, want)
		}
	}
	marked := map[string]bool{}
	for _, m := range r.sent.marks {
		marked[m.RuleID] = m.Day == guardDay
	}
	for _, id := range []string{"candidate_reject:USD:1", "candidate_reject:USD:2", "candidate_reject:USD:3"} {
		if !marked[id] {
			t.Errorf("no mark %s: %v", id, r.sent.marks)
		}
	}
}

// covers: A2
func TestRejectSummarySkipsSent(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	r.sent.marks = []store.SentMark{{RuleID: "candidate_reject:USD:2", Day: guardDay}}
	okThenStale(t, r, 1, 2, 3)
	texts := r.sender.Texts()
	if len(texts) != 1 {
		t.Fatalf("sends %d, want 1: %q", len(texts), texts)
	}
	if len(linesWith(texts[0], "U1")) != 1 || len(linesWith(texts[0], "U2")) != 0 || len(linesWith(texts[0], "U3")) != 1 {
		t.Errorf("message %q, want U1 and U3 only", texts[0])
	}
	// every underlying is marked now: the next rejection sends nothing
	r.write(t, crow(1, 10, "stale_quote", "run3", guardAt(7)), crow(2, 20, "stale_quote", "run3", guardAt(7)),
		crow(3, 30, "stale_quote", "run3", guardAt(7)))
	if n := len(r.sender.Texts()); n != 1 {
		t.Fatalf("sends %d after every underlying was marked", n)
	}
}

// covers: A3
func TestRejectSummarySendFailNoMark(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	r.sender.SetErr(errors.New("down"))
	okThenStale(t, r, 1, 2, 3)
	if n := len(r.sender.Texts()); n != 1 {
		t.Fatalf("send attempts %d, want 1", n)
	}
	if len(r.sent.marks) != 0 {
		t.Fatalf("marked after a failed send: %v", r.sent.marks)
	}
}

// covers: A1
func TestRejectSummaryListsEveryUnderlying(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	var uls []int
	for ul := 1; ul <= 33; ul++ {
		uls = append(uls, ul)
	}
	okThenStale(t, r, uls...)
	texts := r.sender.Texts()
	if len(texts) != 1 {
		t.Fatalf("sends %d, want 1", len(texts))
	}
	if n := len(strings.Split(texts[0], "\n")); n != 34 {
		t.Fatalf("message of %d lines, want the header and 33 underlyings: %q", n, texts[0])
	}
	for _, ul := range uls {
		if got := linesWith(texts[0], fmt.Sprintf("U%d", ul)); len(got) != 1 {
			t.Errorf("lines of U%d: %q", ul, got)
		}
	}
	if len(r.sent.marks) != 33 {
		t.Errorf("marks %d, want one per underlying", len(r.sent.marks))
	}
}

// covers: A1
func TestRejectSummaryOverLongMessage(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	var uls []int
	for ul := 1; ul <= 100; ul++ {
		uls = append(uls, ul)
	}
	okThenStale(t, r, uls...)
	texts := r.sender.Texts()
	if len(texts) != 1 {
		t.Fatalf("sends %d, want 1", len(texts))
	}
	// Telegram refuses a text of more than 4096 characters
	if n := utf8.RuneCountInString(texts[0]); n > 4096 {
		t.Fatalf("message of %d characters", n)
	}
	lines := strings.Split(texts[0], "\n")
	listed := len(lines) - 2 // without the header and the count of the rest
	if want := fmt.Sprintf("另有 %d 只", 100-listed); lines[len(lines)-1] != want {
		t.Fatalf("last line %q, want %q", lines[len(lines)-1], want)
	}
	if len(r.sent.marks) != listed {
		t.Fatalf("marks %d, want the %d listed underlyings", len(r.sent.marks), listed)
	}
	// the underlyings left out have no mark, so the next rejection tells them
	var again []store.Candidate
	for _, ul := range uls {
		again = append(again, crow(ul, ul*10, "stale_quote", "run3", guardAt(7)))
	}
	r.write(t, again...)
	texts = r.sender.Texts()
	if len(texts) != 2 {
		t.Fatalf("sends %d, want 2", len(texts))
	}
	for _, ul := range uls {
		sym := fmt.Sprintf("U%d", ul)
		if n := len(linesWith(texts[0], sym)) + len(linesWith(texts[1], sym)); n != 1 {
			t.Errorf("%s listed %d times in the two messages", sym, n)
		}
	}
	if len(r.sent.marks) != 100 {
		t.Errorf("marks %d, want 100", len(r.sent.marks))
	}
}

// covers: A1
func TestRejectSummaryOneLinePerUnderlying(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	// the same underlying is kept in two kinds of one write
	rows := func(reason, run string, at time.Time) []store.Candidate {
		put, call := crow(1, 11, reason, run, at), crow(1, 12, reason, run, at)
		call.Kind = "covered_call"
		return []store.Candidate{put, call}
	}
	r.write(t, rows("", "run1", guardAt(0))...)
	r.write(t, rows("stale_quote", "run2", guardAt(6))...)
	texts := r.sender.Texts()
	if len(texts) != 1 || len(linesWith(texts[0], "U1")) != 1 {
		t.Fatalf("texts %q, want one line of U1", texts)
	}
	if len(r.sent.marks) != 1 {
		t.Errorf("marks %v", r.sent.marks)
	}
}
