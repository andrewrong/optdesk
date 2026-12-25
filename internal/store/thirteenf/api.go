// Package thirteenf declares the store of 13F filings as filed: the cover, the other included managers and every
// holding row of one filing, in masters.filing, masters.filing_manager and masters.holding. A filing does not change
// at SEC, so the store is insert-only. A CIK is kept and read without its leading zeros. It holds declarations only.
package thirteenf

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Filing is the listing entry and the cover of one filing. CIK is the filer, Accession as SEC writes it. A zero
// AcceptedAt means SEC gave none. AmendmentNo is 0 and AmendmentType empty for an original. TableValueTotal is in
// US dollars.
type Filing struct {
	CIK             string
	Accession       string
	Form            string
	Period          contracts.Day
	FilingDate      contracts.Day
	AcceptedAt      time.Time
	IsAmendment     bool
	AmendmentNo     int
	AmendmentType   string
	ReportType      string
	ManagerName     string
	TableEntryTotal int
	TableValueTotal int64
	FetchedAt       time.Time
}

// Manager is one other included manager; holding rows refer to Seq. Name, CIK and FileNumber may each be empty.
type Manager struct {
	Seq        int
	Name       string
	CIK        string
	FileNumber string
}

// Holding is one holding row as filed. AmountType is "SH" or "PRN", PutCall "", "Put" or "Call", OtherManagers are
// Seq numbers (nil when none).
type Holding struct {
	Issuer        string
	Class         string
	CUSIP         string
	ValueUSD      int64
	Amount        int64
	AmountType    string
	PutCall       string
	Discretion    string
	OtherManagers []int
	VotingSole    int64
	VotingShared  int64
	VotingNone    int64
}

// Document is one whole filing. Holdings are in the order of the rows of the filing.
type Document struct {
	Filing   Filing
	Managers []Manager
	Holdings []Holding
}

// Writer saves filings.
type Writer interface {
	// SaveFiling writes the whole document in one transaction, all or nothing. A filing whose (CIK, accession)
	// exists writes nothing and returns false with no error.
	SaveFiling(ctx context.Context, doc Document) (bool, error)
}

// Reader reads saved filings.
type Reader interface {
	// Filings returns the covers of the CIK with a period on or after from, amendments and notices included,
	// ordered by period and then acceptance instant.
	Filings(ctx context.Context, cik string, from contracts.Day) ([]Filing, error)
	// Filing returns one whole filing, managers by Seq and holdings in filed order; false when it is not saved.
	Filing(ctx context.Context, cik, accession string) (Document, bool, error)
}

// Store is the Writer and the Reader.
type Store interface {
	Writer
	Reader
	Close() error
}

// ViewReader reads the filings of many CIKs at once through the views rd.master_filing_r1 and
// rd.master_holding_r1, which the page role may read.
type ViewReader interface {
	// FilingsOf returns the whole documents of the CIKs with a period on or after from, ordered by CIK, period and
	// acceptance instant, in a number of queries that does not grow with the filings. No CIK gives an empty slice.
	FilingsOf(ctx context.Context, ciks []string, from contracts.Day) ([]Document, error)
	Close() error
}

// OpenViewsFunc opens a ViewReader from a connection string.
type OpenViewsFunc func(ctx context.Context, dsn string) (ViewReader, error)

// OpenFunc opens a Store from a connection string.
type OpenFunc func(ctx context.Context, dsn string) (Store, error)
