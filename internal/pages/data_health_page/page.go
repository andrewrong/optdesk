package data_health_page

import (
	"context"
	"log/slog"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/jobrunapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/finding"
	"github.com/andrewrong/optdesk/internal/store/jobrun"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

// Input is what Build reads: the clock as a value (Now), the day, the coverage reader, the jobs and the owner's form.
type Input struct {
	Now   time.Time
	Today contracts.Day
	Cov   coverage.Reader
	Log   *slog.Logger // takes a WARN line for each failed read of the datasets block; nil: no log
	Jobs  []Job
	Gaps  GapView // the store's gaps for datasets with a contract; nil: the ledger cells
	Form  *Form   // nil without owner edit

	Zone *time.Location // the owner's zone, in which the page writes its times; nil: UTC

	Gateways []GatewayInput // one per gateway; empty: no gateways block

	Runs    jobrun.JobRunReader   // nil: no running lines
	Figures jobrunapi.FiguresFunc // the figures of the open runs at Now; nil: no running lines

	Checks finding.Reader // the newest data check run; nil: data_check is null and there is no gap

	// ReportLines say per market the day of its last daily report and whether it was sent and why not; they follow
	// the note of the data_check block.
	ReportLines []string

	OptionOpen runview.Reader // the run records of the option-open datasets; nil: no option_open block and no gap

	Work WorkItems // the work ledger; nil: no completion block

	// WindowEnd is the end of the window in which the job asks for the subject on day, "" the last one of the day.
	// false, or a nil func: the window lasts until the day is over in the zone of the job.
	WindowEnd func(ctx context.Context, job string, day contracts.Day, subject string) (time.Time, bool)
}

// shownLayout is a time as the completion block prints it.
const shownLayout = "01-02 15:04"

// zone is the zone in which the page writes its times.
func (in Input) zone() *time.Location {
	if in.Zone == nil {
		return time.UTC
	}
	return in.Zone
}

// ownerTime is t as the owner reads it.
func (in Input) ownerTime(t time.Time) string { return t.In(in.zone()).Format(shownLayout) }

// Newest is the newest observation of one FRED series and its age in days at Today.
type Newest struct {
	SeriesID string        `json:"series_id"`
	Day      contracts.Day `json:"day"`
	AgeDays  int           `json:"age_days"`
}

// Dataset is one row of the page.
type Dataset struct {
	DatasetID string   `json:"dataset_id"`
	Label     string   `json:"label"`
	JobID     *string  `json:"job_id"`
	Calendar  string   `json:"calendar"`
	GapDays   int      `json:"gap_days"`
	RepairAll string   `json:"repair_all"`
	Newest    []Newest `json:"newest"`
	Cells     []Cell   `json:"cells"`

	FailuresTotal      int          `json:"failures_total"`
	FailuresHidden     int          `json:"failures_hidden"`
	FailuresHiddenText string       `json:"failures_hidden_text"`
	Repeated           []FailureRow `json:"repeated_failures"`
}

// GlossaryRow explains one word of the page.
type GlossaryRow struct {
	Term string `json:"term"`
	Text string `json:"text"`
}

// Gap says that part of the page could not be built.
type Gap struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

type formVM struct {
	PostPath string `json:"post_path"`
	Expires  string `json:"expires"`
	MAC      string `json:"mac"`
}

type viewModel struct {
	Schema        string        `json:"schema"`
	SchemaVersion int           `json:"schema_version"`
	RunID         string        `json:"run_id"`
	BuiltAt       string        `json:"built_at"`
	Form          *formVM       `json:"form"`
	Running       []runningVM   `json:"running,omitempty"`
	Gateways      []GatewayVM   `json:"gateways,omitempty"`
	Datasets      []Dataset     `json:"datasets"`
	Glossary      []GlossaryRow `json:"glossary"`
	OverwriteNote string        `json:"overwrite_note"`
	Gaps          []Gap         `json:"gaps"`
	FailuresNote  string        `json:"failures_note"`
	FailuresNone  string        `json:"failures_none_text"`
	DataCheck     *DataCheckVM  `json:"data_check"`
	OptionOpen    *OptionOpenVM `json:"option_open,omitempty"`
	Completion    *CompletionVM `json:"completion,omitempty"`
}
