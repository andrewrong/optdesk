package optionledger

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

// sampleFlexError is the error_code of the captured flex_fetch rows of login main that holds code.
func sampleFlexError(t *testing.T, code string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/flex_fetch_failures.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		f := strings.Split(line, "\t")
		if len(f) > 2 && f[0] == "main" && strings.HasSuffix(f[2], "code="+code) {
			return f[2]
		}
	}
	t.Fatalf("no sample row with code %s", code)
	return ""
}

type sampleErr struct{ text string }

func (e sampleErr) Error() string           { return e.text }
func (sampleErr) Kind() contracts.ErrorKind { return contracts.Permanent }

type errSource struct{ err error }

func (s errSource) Fetch(context.Context, sources.FlexRequest) (sources.FlexReport, error) {
	return sources.FlexReport{}, s.err
}

func TestRequiredLoginFailureNamesFlexCause(t *testing.T) {
	// covers: A1
	t.Parallel()
	src := errSource{sampleErr{sampleFlexError(t, "1012")}}
	j, _ := build(t, []FlexRun{{Name: "main", QueryIDs: []string{"998877"}, Required: true, Source: src}}, nil)
	res := j.Run(context.Background(), "2026-11-10", nil)
	if res.Err == nil {
		t.Fatal("required login must fail")
	}
	got := res.Err.Error()
	for _, want := range []string{"required login main failed", "flex_error code=1012"} {
		if !strings.Contains(got, want) {
			t.Errorf("error %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "998877") {
		t.Errorf("error %q holds the query id", got)
	}
}

func TestRequiredLoginNotConfiguredNamesStatus(t *testing.T) {
	// covers: A2
	t.Parallel()
	j, _ := build(t, []FlexRun{{Name: "main", QueryIDs: []string{"q1"}, Required: true}}, nil)
	res := j.Run(context.Background(), "2026-11-10", nil)
	if res.Err == nil || !strings.Contains(res.Err.Error(), "required login main failed: not_configured") {
		t.Fatalf("error %v, want the status not_configured", res.Err)
	}
}
