//go:build pg

package jobrequestpg

import (
	"context"
	"testing"
	"time"
)

// covers: A3
func TestArrivedReturnsWhenARequestIsPosted(t *testing.T) {
	t.Parallel()
	name := newDatabase(t)
	web, runner := openAs(t, name, "ot_w_settings"), openAs(t, name, "ot_runner")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// A new listener returns at once: what was posted before it is to be read.
	if err := runner.Arrived(ctx); err != nil {
		t.Fatal(err)
	}
	row := enqueue(t, web, req("calendar_refresh", false)).Row
	if err := runner.Arrived(ctx); err != nil {
		t.Fatalf("after a post: %v", err)
	}
	if err := web.Withdraw(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if err := runner.Arrived(ctx); err != nil {
		t.Fatalf("after a withdrawal: %v", err)
	}
}
