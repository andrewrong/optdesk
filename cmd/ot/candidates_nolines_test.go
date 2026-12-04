package main

import (
	"reflect"
	"testing"
	"time"
)

// covers: A2
func TestCandidatesWithoutLines(t *testing.T) {
	t.Parallel()
	cfg := candidatesConfig(time.UTC, "r", "b", "candidates", candidateReaders{})
	if _, ok := reflect.TypeOf(cfg).FieldByName("ValueLines"); ok {
		t.Fatal("Config still has ValueLines")
	}
	if cfg.Buy == nil {
		t.Fatal("nil Buy")
	}
}
