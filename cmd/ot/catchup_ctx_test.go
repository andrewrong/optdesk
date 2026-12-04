package main

import (
	"context"
	"errors"
	"testing"
)

func TestCatchupWiringHonorsCallerCtx(t *testing.T) {
	t.Parallel()
	// covers: A4
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cal := &failCal{err: errors.New("must not be asked")}
	cs, err := catchUpContracts(ctx, quietLog(), cal, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		_ = c.Expected.Calendar.Sessions("2026-11-24", "2026-12-04")
		_ = c.Expected.Calendar.Shift("2026-12-01", 1)
	}
	if n := cal.calls.Load(); n != 0 {
		t.Fatalf("%d calendar reads after the caller ctx was cancelled", n)
	}
}
