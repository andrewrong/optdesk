package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Design: docs/design/sources-check.md.

// checkField is one compared value of a row. Tol is the largest difference two numbers may have and still be the
// same value; 0 compares exactly.
type checkField struct {
	Name, Value string
	Tol         float64
}

// checkRow is one stored or fetched row: its key, the source it came from and its compared values.
type checkRow struct {
	Key    string
	Source string
	Fields []checkField
}

func (r checkRow) String() string {
	parts := make([]string, 0, len(r.Fields)+1)
	for _, f := range r.Fields {
		parts = append(parts, f.Name+"="+f.Value)
	}
	return strings.Join(parts, " ") + " source=" + r.Source
}

// checkDiff is one line of the report: kind is missing (fetched, not stored), extra (stored, not fetched) or differs.
type checkDiff struct {
	Kind          string
	Key           string
	Stored, Fresh *checkRow
}

func (d checkDiff) String() string {
	switch d.Kind {
	case "missing":
		return fmt.Sprintf("missing %s fetched %s", d.Key, d.Fresh)
	case "extra":
		return fmt.Sprintf("extra %s stored %s", d.Key, d.Stored)
	}
	return fmt.Sprintf("differs %s stored %s fetched %s", d.Key, d.Stored, d.Fresh)
}

// diffRows compares the stored rows with the fetched ones by key and returns the differences ordered by key.
func diffRows(stored, fetched map[string]checkRow) []checkDiff {
	keys := map[string]bool{}
	for k := range stored {
		keys[k] = true
	}
	for k := range fetched {
		keys[k] = true
	}
	order := make([]string, 0, len(keys))
	for k := range keys {
		order = append(order, k)
	}
	slices.Sort(order)
	var out []checkDiff
	for _, k := range order {
		s, hasS := stored[k]
		f, hasF := fetched[k]
		switch {
		case !hasS:
			out = append(out, checkDiff{Kind: "missing", Key: k, Fresh: &f})
		case !hasF:
			out = append(out, checkDiff{Kind: "extra", Key: k, Stored: &s})
		case !sameCheckRow(s, f):
			out = append(out, checkDiff{Kind: "differs", Key: k, Stored: &s, Fresh: &f})
		}
	}
	return out
}

func sameCheckRow(s, f checkRow) bool {
	if s.Source != f.Source || len(s.Fields) != len(f.Fields) {
		return false
	}
	for i := range s.Fields {
		if !sameValue(s.Fields[i], f.Fields[i]) {
			return false
		}
	}
	return true
}

// sameValue is equal text, or two numbers no further apart than the tolerance of the field (the larger of the two).
func sameValue(a, b checkField) bool {
	if a.Value == b.Value {
		return true
	}
	x, errA := strconv.ParseFloat(a.Value, 64)
	y, errB := strconv.ParseFloat(b.Value, 64)
	if errA != nil || errB != nil {
		return false
	}
	tol := math.Max(a.Tol, b.Tol)
	if tol < 0 {
		tol = publishedTol(a.Value, b.Value)
	}
	return math.Abs(x-y) <= tol+1e-12
}

// decimals is the count of digits after the point of a number written as text.
func decimals(s string) int {
	_, frac, ok := strings.Cut(s, ".")
	if !ok {
		return 0
	}
	return len(frac)
}

// publishedTol is half a unit of the last digit the source publishes: the finer of the two texts, at most six digits.
func publishedTol(a, b string) float64 {
	return 0.5 * math.Pow10(-min(max(decimals(a), decimals(b)), 6))
}

// priceTol is half the smallest price step: a cent for dollars, a tenth of a yen for yen. A bar that differs by a whole
// step is a difference.
func priceTol(currency string) float64 {
	if tol, ok := priceTols[currency]; ok {
		return tol
	}
	return 0.005
}

// priceTols are the currencies whose smallest price step is not a cent.
var priceTols = map[string]float64{"JPY": 0.05}

// fxTol is half a unit of the fourth decimal, the precision of the H.10 release; the IB midpoint has five.
const fxTol = 0.00005
