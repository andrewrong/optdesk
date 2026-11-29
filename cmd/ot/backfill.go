package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

func init() { register("backfill", backfill) }

func backfill(a *app, args []string) error {
	fs := flag.NewFlagSet("backfill", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dayFlag := fs.String("day", "", "day YYYY-MM-DD to backfill (required)")
	job := fs.String("job", "", "job id to backfill (default: one request per runnable job)")
	force := fs.Bool("force", false, "ask for a forced run")
	var ef enqueueFlags
	ef.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dayFlag == "" {
		return fmt.Errorf("--day is required")
	}
	clk := a.deps.newClock()
	day, err := dayOrDefault(clk, *dayFlag)
	if err != nil {
		return err
	}
	if a.profile.Name == "demo" {
		return fmt.Errorf("backfill needs a real profile; the demo profile opens no store")
	}
	var names []string
	if *job != "" {
		names = []string{*job}
	}
	return enqueue(context.Background(), a, "backfill", buildRequests(names, day, clk.Now(), *force, false), ef)
}
