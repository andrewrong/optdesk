package optionopen

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

func classesAsked(r *rig) map[string]int {
	out := map[string]int{}
	for _, c := range r.brk.asked {
		out[c.TradingClass]++
	}
	return out
}

func TestResolveSkipsNonStandardClass(t *testing.T) { // covers: A1
	t.Parallel()
	r := newRig(chainOf("AAPL1", 990, 1010, expiry30), chainOf("AAPL", 990, 1010, expiry30))
	res := r.run(t, NewResolve, ResolveOptions{}, "AAPL")
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	got := classesAsked(r)
	if got["AAPL"] == 0 || len(got) != 1 {
		t.Fatalf("only the standard class is asked: %v", got)
	}
	for _, refs := range r.opts.refs {
		for _, ref := range refs {
			if ref.TradingClass != "AAPL" {
				t.Fatalf("stored non-standard ref: %+v", ref)
			}
		}
	}
}

func TestNonStandardClassNeverStealsOsiBinding(t *testing.T) { // covers: A2
	t.Parallel()
	// the non-standard chain comes first and lists the same expiry and strikes; the held option sits on that expiry
	r := newRig(chainOf("AAPL1", 990, 1010, expiry30), chainOf("AAPL", 990, 1010, expiry30))
	r.acct = fakeAccounts{pos: []store.Position{{SecType: "option", Symbol: "AAPL", Expiry: "2026-12-10", Strike: "100.0", Right: "put",
		Quantity: "-1", Multiplier: "100"}}}
	r.run(t, NewResolve, ResolveOptions{}, "AAPL")
	r.run(t, NewResolve, ResolveOptions{}, "AAPL")
	got := classesAsked(r)
	if got["AAPL"] == 0 || len(got) != 1 {
		t.Fatalf("a non-standard contract is never a candidate: %v", got)
	}
	held := false
	for _, c := range r.brk.asked {
		held = held || (c.Right == "P" && c.Strike == "100.0" && c.TradingClass == "AAPL")
	}
	if !held {
		t.Fatal("the held contract is asked on the standard class")
	}
}

func TestNonStandardClassSkipLogged(t *testing.T) { // covers: A3
	t.Parallel()
	r := newRig(chainOf("AAPL1", 990, 1010, expiry30, "20270219"), chainOf("AAPL2", 990, 1010, expiry30), chainOf("AAPL", 990, 1010, expiry30))
	r.run(t, NewResolve, ResolveOptions{}, "AAPL")
	for _, class := range []string{"AAPL1", "AAPL2"} {
		n := 0
		for _, l := range r.logs {
			if strings.Contains(l, "class="+class) && strings.Contains(l, "symbol=AAPL") && strings.Contains(l, "expiry=") {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("class %s logged %d times: %v", class, n, r.logs)
		}
	}
}
