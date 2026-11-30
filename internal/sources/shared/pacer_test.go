package shared

import (
	"testing"
	"time"
)

func TestPacerReserve(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	p := &Pacer{}
	if d := p.Reserve(now, time.Second); d != 0 {
		t.Fatalf("first waits %v", d)
	}
	if d := p.Reserve(now, time.Second); d != time.Second {
		t.Fatalf("second waits %v", d)
	}
	if d := p.Reserve(now, time.Second); d != 2*time.Second {
		t.Fatalf("third waits %v", d)
	}
	if d := p.Reserve(now.Add(10*time.Second), time.Second); d != 0 {
		t.Fatalf("after idle waits %v", d)
	}
}
