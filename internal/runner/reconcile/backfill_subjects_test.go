package reconcile

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// ranSubjects are the subjects the job was run for, sorted.
func ranSubjects(j *fakeJob) []string {
	var out []string
	for _, k := range j.calls {
		out = append(out, k.SubjectKey)
	}
	slices.Sort(out)
	return out
}

func TestBackfillRunsOnlyNamedSubjects(t *testing.T) {
	// covers: A1
	t.Parallel()
	for _, force := range []bool{false, true} {
		l := bfSetup(bfDay, keyA, keyB, keyC)
		// b is confirmed without value: named, it runs again
		l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{keyB: store.StatusNoValue}
		job := &fakeJob{keys: []contracts.ExpectedKey{keyA, keyB, keyC}}
		res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, nil,
			runner.BackfillOptions{Force: force, Subjects: []string{keyA.SubjectKey, keyB.SubjectKey}})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := ranSubjects(job), []string{keyA.SubjectKey, keyB.SubjectKey}; !slices.Equal(got, want) {
			t.Fatalf("force %v: ran %v, want %v", force, got, want)
		}
		if len(res.Keys) != 2 {
			t.Fatalf("force %v: lines %+v", force, res.Keys)
		}
	}
}

func TestBackfillForceTouchesOnlyNamedSubjects(t *testing.T) {
	// covers: A2
	t.Parallel()
	l := bfSetup(bfDay, keyA, keyB, keyC)
	l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{keyA: store.StatusPresent, keyB: store.StatusPresent}
	job := &fakeJob{keys: []contracts.ExpectedKey{keyA, keyB, keyC}}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, nil,
		runner.BackfillOptions{Force: true, Subjects: []string{keyA.SubjectKey, keyC.SubjectKey}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ranSubjects(job), []string{keyA.SubjectKey, keyC.SubjectKey}; !slices.Equal(got, want) {
		t.Fatalf("ran %v, want %v", got, want)
	}
	if lineOf(t, res, keyA).Group != runner.GroupRerun || lineOf(t, res, keyC).Group != runner.GroupRan || len(res.Keys) != 2 {
		t.Fatalf("lines %+v", res.Keys)
	}
}

func TestBackfillSkipsConfirmedNoValue(t *testing.T) {
	// covers: A3
	t.Parallel()
	l := bfSetup(bfDay, keyA, keyB)
	l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{keyB: store.StatusNoValue}
	job := &fakeJob{keys: []contracts.ExpectedKey{keyA, keyB}}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ranSubjects(job), []string{keyA.SubjectKey}; !slices.Equal(got, want) {
		t.Fatalf("ran %v, want %v", got, want)
	}
	line := lineOf(t, res, keyB)
	if line.Group != runner.GroupAlreadyPresent || line.ReasonCode != "no_value" || line.Mark != "no_value" {
		t.Fatalf("line of the confirmed key %+v", line)
	}
	if !slices.Equal(res.Absent, []contracts.ExpectedKey{keyB}) || len(res.AlreadyPresent) != 0 {
		t.Fatalf("absent %v, already present %v", res.Absent, res.AlreadyPresent)
	}
}
