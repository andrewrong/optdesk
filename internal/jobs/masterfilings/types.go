package masterfilings

import (
	"log/slog"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

// Link is one CIK of a manager and the report periods it covers, both ends inclusive; an empty end is open.
// NameMatch is a word the filer name on the cover must hold, in any case.
type Link struct {
	CIK       string
	From, To  contracts.Day
	NameMatch string
}

// Manager is one followed manager: the CIKs it filed under.
type Manager struct {
	Slug  string
	Chain []Link
}

// Store is what the job reads and writes.
type Store interface {
	thirteenf.Writer
	thirteenf.Reader
}

// NewMasterFilingsFunc is the constructor of the job (New). A nil logger logs nowhere.
type NewMasterFilingsFunc func(sources.ThirteenFSource, Store, []Manager, clock.Clock, *slog.Logger) (contracts.Job, error)
