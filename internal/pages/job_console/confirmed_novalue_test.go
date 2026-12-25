package job_console

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// A key the request did not run because the source had confirmed there is no value says so, not that it exists.
func TestConfirmedNoValueLineSaysSo(t *testing.T) {
	// covers: A3
	t.Parallel()
	l := line("already_present", "")
	l.ReasonCode, l.Mark = "no_value", "no_value"
	k := one(t, row(1, jobrequest.StateDone, l)).Requests[0].Keys[0]
	if k.Outcome != "nothing_found" || k.Reason != "no_value" || k.Present != presentNoValue {
		t.Fatalf("outcome %q reason %q present %q", k.Outcome, k.Reason, k.Present)
	}
	if want := "未发现数据: 数据源已确认没有值，本次未运行"; k.OutcomeText != want {
		t.Fatalf("text %q, want %q", k.OutcomeText, want)
	}
}
