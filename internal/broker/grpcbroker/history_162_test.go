package grpcbroker

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/andrewrong/optdesk/internal/contracts"
	pb "github.com/andrewrong/optdesk/internal/contracts/genpb"
)

// noDataAnswer is what a caller of Bars looks for with errors.As.
type noDataAnswer interface {
	error
	NoDataText() string
}

func barsError(t *testing.T, message string) error {
	t.Helper()
	c, _ := serveBars(t, &fakeBars{answer: func(*pb.BarsRequest) (*pb.BarsResponse, error) {
		return nil, status.Error(codes.Unknown, message)
	}})
	_, err := c.Bars(context.Background(), query())
	if err == nil {
		t.Fatalf("%q: want an error", message)
	}
	return err
}

// covers: A1
func TestBars162NoDataText(t *testing.T) {
	t.Parallel()
	sample, err := os.ReadFile("testdata/hmds_162_sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for line := range strings.Lines(string(sample)) {
		// error <symbol> <end> 162 <IBKR text>
		f := strings.SplitN(strings.TrimSpace(line), " ", 5)
		if len(f) != 5 || f[0] != "error" || f[3] != "162" {
			continue
		}
		seen++
		got := barsError(t, "broker error 162: "+f[4])
		var nd noDataAnswer
		if !errors.As(got, &nd) {
			t.Fatalf("%s: %v is not a no-data answer", f[1], got)
		}
		if !strings.Contains(nd.NoDataText(), f[4]) {
			t.Fatalf("%s: text %q lost %q", f[1], nd.NoDataText(), f[4])
		}
		if kindErr(t, got) != contracts.Retryable {
			t.Fatalf("%s: kind of %v", f[1], got)
		}
	}
	if seen != 2 {
		t.Fatalf("sample error lines %d, want 2", seen)
	}
}

// The texts other than the no-data sentence are not captured from IBKR; they stand for any other 162.
func TestBars162OtherTextIsFailure(t *testing.T) {
	t.Parallel()
	const head = "broker error 162: Historical Market Data Service error message:"
	for name, message := range map[string]string{
		"no permission":     head + "No market data permissions for TSEJ STK",
		"cancelled":         head + "API historical data query cancelled: 4",
		"unreadable":        head + "?",
		"other no data":     head + "no data farm is connected",
		"sentence, not 162": "broker error 200: HMDS query returned no data",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := barsError(t, message)
			if _, ok := errors.AsType[noDataAnswer](got); ok {
				t.Fatalf("%v is taken as no data", got)
			}
			if strings.Contains(message, "162") && kindErr(t, got) != contracts.Retryable {
				t.Fatalf("want Retryable, got %v", got)
			}
		})
	}
}
