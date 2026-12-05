// Package openquote declares the stores of the option open pull (docs/design/option-open-pull.md, Interface):
// the rows of obs.option_open, the plan of plan.option_open_item, the marks of master.option_not_listed and the
// contract lookup master.option_contract. It holds declarations only; the implementation is
// internal/store/optionopenpg.
package openquote

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// DSNEnvOptionOpen names the line that holds the DSN of the role ot_w_option_open, the writer of the three jobs
// option_open_resolve (and its gap pass), option_open_plan and option_open.
const DSNEnvOptionOpen = "OT_PG_DSN_OPTION_OPEN"

// SlotRefresh is the value of the slot of a row of the refresh button. It is set by the overlay reader of `ot
// serve` and never by a writer: a stored row has a slot of four digits ("0945"), and the writer refuses SlotRefresh.
// Pages copy the slot into the source of a quote: four digits are the open pull, SlotRefresh is the refresh.
const SlotRefresh = "refresh"

// OptionOpenWriter appends the rows of obs.option_open.
type OptionOpenWriter interface {
	// InsertOptionOpen writes the rows in one transaction (all rows or none). The write is an upsert guarded by
	// rank on the key (session day, capture id, slot, instrument id): status 1 beats status 2, which beats any other
	// status; a row of the same rank replaces a stored one only when it differs and is not thinner. So the write of
	// the same item twice is idempotent and a stored not-ok row never blocks a later ok one. A -1, NaN or infinity
	// in a numeric column is stored as null. A row whose slot is SlotRefresh is a Permanent error and nothing is
	// written. No rows make no database call.
	InsertOptionOpen(ctx context.Context, rows []contracts.OptionOpen) error
}

// OptionOpenReader reads obs.option_open through the view rd.option_open_r1.
type OptionOpenReader interface {
	// OptionOpen returns the rows of the session day, the newest row of each instrument: the greatest
	// received_at, ties by slot and capture id; ordered by instrument id. A day with no rows gives an empty slice.
	// Instants are UTC.
	OptionOpen(ctx context.Context, day contracts.Day) ([]contracts.OptionOpen, error)
}

// OptionOpenSlotReader reads the rows one slot stored, for the items of a batch; the pull of the open reads it
// before it asks the broker. It is not part of Stores: the store that optionopenpg.Open returns implements it.
type OptionOpenSlotReader interface {
	// OptionOpenSlot returns the rows stored for the session day and the slot whose instrument id is in
	// instrumentIDs: one row for each instrument that has one (the newest by received_at), ordered by instrument id;
	// an instrument with no row gives none. No ids make no database call. A slot of SlotRefresh is a Permanent
	// error. Instants are UTC. It reads through rd.option_open_r1.
	OptionOpenSlot(ctx context.Context, day contracts.Day, slot string, instrumentIDs []int64) ([]contracts.OptionOpen, error)
}

// OptionOpenStore is the writer and the reader of obs.option_open.
type OptionOpenStore interface {
	OptionOpenWriter
	OptionOpenReader
}

// OptionOpenPlanStore writes and reads plan.option_open_item.
type OptionOpenPlanStore interface {
	// PutPlan writes the items in one transaction; an item whose key (session day, slot, plan id, instrument id)
	// exists is left as it is. No items make no database call.
	PutPlan(ctx context.Context, items []contracts.OptionOpenItem) error
	// Plan returns the items of the session day and slot of the latest plan of each underlying (the plan id with
	// the greatest planned_at among the rows of that underlying), ordered by underlying id and rank. With
	// underlyingIDs it returns those underlyings only; without, all. A day with no plan gives an empty slice.
	Plan(ctx context.Context, day contracts.Day, slot string, underlyingIDs ...int64) ([]contracts.OptionOpenItem, error)
}

// NotListedKey is the identity of a mark of master.option_not_listed.
type NotListedKey struct {
	UnderlyingID int64
	Expiry       contracts.Day
	Strike       string // text, as in the key of the contract
	Right        string // "P" or "C"
	TradingClass string
}

// OptionNotListedStore keeps the contracts IBKR answered none for until their retry_at. The resolve job is its
// only writer.
type OptionNotListedStore interface {
	// AddNotListed writes the marks in one transaction; a mark whose key exists is replaced (a contract asked again
	// after its retry_at and found not listed again gets the new checked_at, retry_at and error). No marks make no
	// database call.
	AddNotListed(ctx context.Context, marks []contracts.OptionNotListed) error
	// NotListed returns the marks not yet due at now (retry_at after now), ordered by key.
	NotListed(ctx context.Context, now time.Time) ([]contracts.OptionNotListed, error)
	// RemoveNotListed removes the mark of key; it reports whether one was removed.
	RemoveNotListed(ctx context.Context, key NotListedKey) (bool, error)
	// RemoveNotListedByUnderlying removes every mark of the underlying and returns how many.
	RemoveNotListedByUnderlying(ctx context.Context, underlyingID int64) (int, error)
	// RemoveNotListedExpired removes the marks whose expiry is before the day and returns how many.
	RemoveNotListedExpired(ctx context.Context, day contracts.Day) (int, error)
}

// OptionRef is one option contract and the instrument id it has in master.instrument. The contract identity is
// every field but InstrumentID. Multiplier is decimal text ("100"); Expiry is a day; Right is "P" or "C".
type OptionRef struct {
	UnderlyingID int64
	Currency     string
	Exchange     string
	TradingClass string
	Multiplier   string
	Expiry       contracts.Day
	Strike       string
	Right        string
	InstrumentID int64
	// Retired is true when the pre-open listing no longer shows the contract (retired_at is set). The plan, the
	// gap pass and the pull skip a retired contract; a contract listed again is not retired.
	Retired bool
}

// OptionContractStore is the one lookup from a contract to its stored instrument id (master.option_contract).
type OptionContractStore interface {
	// PutOption stores the contract; a contract that exists gets the new InstrumentID and resolved_at.
	PutOption(ctx context.Context, ref OptionRef) error
	// ListOptions returns the contracts of the underlying ordered by expiry, strike (numeric), right and trading
	// class; an underlying with none gives an empty slice.
	ListOptions(ctx context.Context, underlyingID int64) ([]OptionRef, error)
}

// OptionRetireStore sets and clears retired_at of master.option_contract. It is separate from Stores.
type OptionRetireStore interface {
	// SetRetired sets retired_at (now) of the contracts, found by their identity (InstrumentID is ignored), or
	// clears it when retired is false. A contract that does not exist is skipped. No contracts make no database call.
	SetRetired(ctx context.Context, refs []OptionRef, retired bool) error
}

// ListingRecord is one contract of one answer of the pre-open listing: a row of master.option_listing. Strike and
// Multiplier are the broker's decimal text; Deliverable is the delivery text of the answer, empty when it has none.
type ListingRecord struct {
	SessionDay   contracts.Day
	UnderlyingID int64
	Expiry       contracts.Day
	Class        string
	Right        string // "C" or "P"
	ConID        int64
	Strike       string
	Multiplier   string
	Deliverable  string
	ListedAt     time.Time
}

// OptionTermsRevision asks for a new version of the terms of one option: the strike and multiplier of the listing,
// from Day on (the session day of the listing that showed them).
//
// Right and Expiry are the listed right and expiry (empty: keep the stored ones); OSI is the osi identifier the new
// terms have (empty: the identifier is not rebound); ExclusionFrom is the session day the capture is marked wrong from
// (empty: the day the current version became valid).
type OptionTermsRevision struct {
	InstrumentID       int64
	Strike, Multiplier string
	Right              string
	Expiry             contracts.Day
	OSI                string
	Day                contracts.Day
	ExclusionFrom      contracts.Day
	Reason             string
}

// OptionTermsReviser writes a new version of option terms.
type OptionTermsReviser interface {
	// ReviseOptionTerms, in one transaction, closes the current version (valid_to) when its strike or multiplier
	// differs from the revision, inserts the new current version with the other columns of the old one, and inserts
	// the row of master.option_capture_exclusion (instrument, Day, Reason). It reports whether the terms changed;
	// when they are equal, or the instrument has no current version, nothing is written. The same revision twice
	// changes the terms once.
	ReviseOptionTerms(ctx context.Context, r OptionTermsRevision) (changed bool, err error)

	// ReviseGroupTerms revises the terms of every revision whose strike, multiplier, right or expiry differs from the
	// current version, all in one transaction: every changed version is closed, then every old osi identifier of a
	// changed instrument whose OSI differs is closed, and only then the new osi identifiers, the new versions and the
	// exclusions are inserted, so a ladder shifted onto the osi of another instrument hits no unique constraint. The
	// ibkr_conid binding is untouched and nothing is deleted. It returns the instrument ids that changed.
	ReviseGroupTerms(ctx context.Context, revs []OptionTermsRevision) (changed []int64, err error)

	// InstrumentsByConID returns the instrument id bound to each ibkr_conid valid now; a conid with none is absent.
	InstrumentsByConID(ctx context.Context, conIDs []int64) (map[int64]int64, error)
}

// OptionListingStore writes master.option_listing. It is separate from Stores.
type OptionListingStore interface {
	// PutListing writes the rows in one transaction; a row whose key (session day, underlying, expiry, class, right,
	// conid) exists is replaced, so the same answer written twice leaves one row. No rows make no database call.
	PutListing(ctx context.Context, rows []ListingRecord) error
	// LastListedDay returns the latest session day on which the conid was listed with the strike (a decimal text,
	// compared as a number); ok is false when there is none.
	LastListedDay(ctx context.Context, conID int64, strike string) (day contracts.Day, ok bool, err error)
}

// ListRecord is one row of master.option_list: one (underlying, expiry, class) group asked of the broker.
// ListedSession is the day D of the pre-open run that listed the group; a group is listed for a session when
// ListedSession equals it, never by resolved_at. A short or error outcome updates TriedAt and Outcome and keeps
// ListedAt and ListedSession.
type ListRecord struct {
	UnderlyingID  int64
	Expiry        contracts.Day
	Class         string
	ListedAt      time.Time
	ListedSession contracts.Day
	Count         int // contracts stored by the listing
	TriedAt       time.Time
	Outcome       string // "listed", "short" or "error"
	// BandLo and BandHi are the confirmed strike range of the group, decimal text; empty means none stored.
	// A short or error outcome keeps the stored band as it keeps ListedAt.
	BandLo      string
	BandHi      string
	Sigma       float64 // the volatility the band was sized with
	SigmaSource string  // "iv", "rv20" or "default"
	InBand      int     // contracts of the group inside the band
}

// ListRunRecord is one row of master.option_list_run: one (session, underlying) of a pre-open run. Session is the
// trading day whose open the list serves, the key day of the run. Expected is the groups to list when the run
// first reached the name, each "expiry|class"; nil (null) until the name's chain answer is known, an empty non-nil
// slice when the answer is known and holds none. Listed is recounted from the
// groups of master.option_list whose ListedSession equals Session. Reason is "not_finished", "none" (a complete
// name) or another reason of the design.
type ListRunRecord struct {
	UnderlyingID int64
	Session      contracts.Day
	Expected     []string
	Listed       int
	Reason       string
	UpdatedAt    time.Time
}

// OptionListStore writes and reads master.option_list and master.option_list_run. It is separate from Stores.
type OptionListStore interface {
	// PutLists writes the rows in one transaction; a row whose key (underlying, expiry, class) exists is replaced.
	// No rows make no database call.
	PutLists(ctx context.Context, rows []ListRecord) error
	// Lists returns the rows of the underlying ordered by expiry and class; none gives an empty slice.
	Lists(ctx context.Context, underlyingID int64) ([]ListRecord, error)
	// PutListRuns writes the rows in one transaction; a row whose key (session, underlying) exists is updated.
	// No rows make no database call.
	PutListRuns(ctx context.Context, rows []ListRunRecord) error
	// ListRuns returns the rows of the session ordered by underlying id; a session with none gives an empty slice.
	ListRuns(ctx context.Context, session contracts.Day) ([]ListRunRecord, error)
}

// Stores is every store of the option open pull on one connection, with Close.
type Stores interface {
	OptionOpenStore
	OptionOpenPlanStore
	OptionNotListedStore
	OptionContractStore
	Close() error
}

// OpenFunc opens the stores from a DSN (internal/store/optionopenpg.Open). The line DSNEnvOptionOpen holds the
// DSN of the writer; `ot serve` opens it with the pages line and calls only the readers.
type OpenFunc func(ctx context.Context, dsn string) (Stores, error)

// CaptureExclusion marks the capture of one option instrument wrong from a session day on (a row of
// master.option_capture_exclusion, written by ReviseOptionTerms).
type CaptureExclusion struct {
	InstrumentID   int64
	FromSessionDay contracts.Day
	Reason         string
}

// CaptureExclusionReader reads master.option_capture_exclusion.
type CaptureExclusionReader interface {
	// CaptureExclusions returns every row, ordered by instrument and from_session_day.
	CaptureExclusions(ctx context.Context) ([]CaptureExclusion, error)
}

// CaptureExclusionStore is a CaptureExclusionReader opened from a DSN that must be closed.
type CaptureExclusionStore interface {
	CaptureExclusionReader
	Close() error
}

// OpenCaptureExclusionFunc opens the reader on the DSN of the pages role (internal/store/instrument.OpenCaptureExclusion).
type OpenCaptureExclusionFunc func(ctx context.Context, dsn string) (CaptureExclusionStore, error)
