// Package sources owns the clients of external data sources.
package sources

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// FREDConfig holds the arguments of NewFREDFunc.
type FREDConfig struct {
	BaseURL string
	// APIKey is passed in by the caller; this package reads no environment.
	APIKey string
	Clock  clock.Clock
}

// FetchPlan names the series to fetch and the observation date range, inclusive.
type FetchPlan struct {
	SeriesIDs []string
	From      contracts.Day
	To        contracts.Day
}

// Source returns the points of a plan with provenance; it returns contracts.TypedError values only.
type Source interface {
	Fetch(ctx context.Context, plan FetchPlan) ([]contracts.SeriesPoint, error)
}

// NewFREDFunc is the constructor of the FRED source (internal/sources/fred.New).
type NewFREDFunc func(FREDConfig) (Source, error)

// FlexSource fetches one IBKR Flex report; it returns contracts.TypedError values only, and none holds
// the token, the query id or an address.
type FlexSource interface {
	Fetch(ctx context.Context, req FlexRequest) (FlexReport, error)
}

// FlexRequest names one query and the inclusive window of the report.
type FlexRequest struct {
	QueryID string
	First   contracts.Day
	Last    contracts.Day
}

// FlexReport is one fetched report: the fetch instant, the SHA-256 of the raw body and its statements.
type FlexReport struct {
	FetchedAt  time.Time
	RawSHA256  string
	Statements []FlexStatement
}

// FlexStatement is one account statement. AccountID is returned only so that the job can map it to an
// alias and drop it; it is never logged. Trades holds the EXECUTION-level trade rows as text;
// OtherLevels counts the rows of other levels. Sections holds the rows of every other direct child of
// the statement, keyed by row element name, each row a text map of every attribute as sent (the account
// attributes included; the job drops them); the container rule is in docs/contracts/sources.md.
type FlexStatement struct {
	AccountID     string
	FromDate      string
	ToDate        string
	Period        string
	WhenGenerated string
	Trades        []map[string]string
	OtherLevels   int
	Sections      map[string][]map[string]string
}

// FlexConfig holds the arguments of NewFlexFunc. Token is passed in by the caller; this package reads
// no environment. Wait pauses between requests and returns early with the context error.
type FlexConfig struct {
	Token string
	Wait  func(ctx context.Context, d time.Duration) error
	Clock clock.Clock
}

// NewFlexFunc is the constructor of the Flex source (internal/sources/flex).
type NewFlexFunc func(FlexConfig) (FlexSource, error)

// ParseFlexFunc parses one Flex body, plain or gzip, with the parser of the client (internal/sources/flex).
// The limit of 50 MB is on the decompressed bytes. RawSHA256 is the hash of the decompressed bytes and
// FetchedAt is left zero for the caller. The errors are typed as those of FlexSource.Fetch.
type ParseFlexFunc func(r io.Reader) (FlexReport, error)

// FlexFile is the content of $OT_HOME/flex.toml: the logins.
type FlexFile struct {
	Logins []FlexLogin
}

// FlexLogin is one [[login]] entry. TokenEnv is the NAME of the variable that holds the token.
// Required is the `required` key (default false): the login that serves the main account; the loader refuses a file with
// no required login or with more than one.
type FlexLogin struct {
	Name         string
	TokenEnv     string
	TradeQueries []string
	Required     bool
}

// LoadFlexFileFunc reads and validates the file at path. Errors wrap ErrFlexNotConfigured (no file) or
// ErrFlexConfig (a bad or unsafe file); their texts name the entry and the field and never a value.
type LoadFlexFileFunc func(path string) (FlexFile, error)

// ErrFlexNotConfigured means there is no flex.toml, or a login's token variable is empty.
var ErrFlexNotConfigured = errors.New("flex: not configured")

// ErrFlexConfig means flex.toml is unsafe or invalid.
var ErrFlexConfig = errors.New("flex: bad configuration")

// HTTPDoer is the HTTP client a source is given; *http.Client satisfies it, and a test passes a fake.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// EarningsConfig holds the arguments of NewEarningsFunc. APIKey is passed in by the caller; this package
// reads no environment. Symbols are the symbols the source is asked for: the JP codes
// for J-Quants, the symbols of the entries without a date for the yfinance source; Alpha Vantage
// ignores them.
// Doer is optional: nil means an http.Client that follows no redirect. Sleep is the wait of the J-Quants
// client between calls and before its one retry; nil means a real wait that returns ctx.Err() on cancel,
// and Alpha Vantage ignores it.
type EarningsConfig struct {
	BaseURL string
	APIKey  string
	Symbols []string
	Doer    HTTPDoer

	Sleep func(ctx context.Context, d time.Duration) error
}

// EarningsListing is one parsed row of an earnings calendar. Dates are YYYY-MM-DD; Estimate is decimal
// text; empty strings mean the source did not say.
type EarningsListing struct {
	Symbol          string
	ReportDate      contracts.Day
	FiscalPeriodEnd contracts.Day
	Estimate        string
	TimeOfDay       string
}

// EarningsSource fetches the earnings calendar of one outside service. One Fetch makes the calls the
// service's budget allows (Alpha Vantage: exactly one request), follows no redirect and never retries on its
// own. Alpha Vantage never retries; J-Quants spaces its calls and retries a 429 once.
// It returns CodedError values only; none holds the key or an address. Only parsed rows are returned.
type EarningsSource interface {
	Fetch(ctx context.Context) ([]EarningsListing, error)
}

// NewEarningsFunc is the constructor of an earnings source (internal/sources/alphavantage.New).
type NewEarningsFunc func(EarningsConfig) (EarningsSource, error)

// CodedError is a typed error that also names the error_code of the earnings_date row the job writes:
// rate_limited (a limit answer or a notice body), http_status, network, not_csv, short_calendar.
type CodedError interface {
	contracts.TypedError
	ErrorCode() string
}

// NewJQuantsFunc is the constructor of the J-Quants earnings source (internal/sources/jquants.New). It
// reads EarningsConfig.Symbols (4-digit JP codes) and makes one call per symbol per Fetch, waiting through
// EarningsConfig.Sleep (12 s between calls, 61 s before the one retry of a 429).
type NewJQuantsFunc func(EarningsConfig) (EarningsSource, error)

// Cursor is the position of a fact fetch: the last day already fetched. The file that holds it is the
// caller's; this package only names the contract.
type Cursor interface {
	// Last returns the last day saved; the zero value with a nil error means none was saved.
	Last() (contracts.Day, error)
	Save(contracts.Day) error
}

// FactPlan names the issuers to fetch (issuer text such as cik:<10 digits>) and the inclusive range of
// filing days to keep.
type FactPlan struct {
	Subjects []string
	From     contracts.Day
	To       contracts.Day
}

// FactSource returns the fundamental facts of a plan with provenance; it returns contracts.TypedError
// values only.
type FactSource interface {
	Fetch(ctx context.Context, plan FactPlan) ([]contracts.FundamentalFact, error)
}

// SECConfig holds the arguments of NewSECFunc. UserAgent is passed in by the caller (cmd/ot reads it
// from the environment); this package reads no environment, and no error carries it.
type SECConfig struct {
	BaseURL   string
	UserAgent string
	Clock     clock.Clock
}

// EDINETConfig holds the arguments of NewEDINETFunc. APIKey is passed in by the caller.
type EDINETConfig struct {
	BaseURL string
	APIKey  string
	Clock   clock.Clock
}

// NewSECFunc is the constructor of the SEC source (internal/sources/sec.New).
type NewSECFunc func(SECConfig) (FactSource, error)

// NewEDINETFunc is the constructor of the EDINET source (declared here; implemented by entry 18 of
// docs/design/valuation.md).
type NewEDINETFunc func(EDINETConfig) (FactSource, error)

// BarPair names one instrument of a bar request: the symbol as the source spells it and its currency.
type BarPair struct {
	Symbol   string
	Currency string
}

// BarRequest names the pairs and the inclusive range of session days to fetch.
type BarRequest struct {
	Pairs []BarPair
	From  contracts.Day
	To    contracts.Day
	// Actions asks for the dividends and splits of the range (BarResult.Actions).
	Actions bool
	// Adjusted asks for the adjusted close of each bar (RefBar.AdjClose).
	Adjusted bool
}

// RefBar is one daily bar of a pair: the session day and the prices as decimal text. Open, High, Low
// and Volume are empty when the source gave none.
type RefBar struct {
	Pair   BarPair
	Day    contracts.Day
	Close  string
	Open   string
	High   string
	Low    string
	Volume string
	// AdjClose is the adjusted close as the source gives it, decimal text; empty when not asked or
	// not given.
	AdjClose string
}

// RefAction is one dividend or split of a pair on a day, as the source lists it. Kind is
// "dividend" or "split"; Value is decimal text (the amount of a dividend, the ratio of a split).
type RefAction struct {
	Pair  BarPair
	Day   contracts.Day
	Kind  string
	Value string
}

// BarUnanswered is a pair the source could not answer, with one of the BarCode constants.
type BarUnanswered struct {
	Pair BarPair
	Code string
}

// BarResult is the answer of one DailyBars call: the bars found and the pairs not answered.
type BarResult struct {
	Bars       []RefBar
	Unanswered []BarUnanswered
	// Actions holds the dividends and splits found, when BarRequest.Actions was set.
	Actions []RefAction
}

// BarSource fetches daily bars of a second source. An implementation fills Open, High, Low and Volume of
// each RefBar when it can. One DailyBars call makes at most the requests its
// service allows and never retries. It returns contracts.TypedError values only, and no text holds a key
// or an address. It returns an error only when the whole source failed; a pair it cannot answer goes in
// the Unanswered list of the result with its code. It may split one call into batches. It stops at the
// deadline of its context and then returns the partial result, with the unanswered pairs and their code.
type BarSource interface {
	DailyBars(ctx context.Context, req BarRequest) (BarResult, error)
}

// BarConfig holds the arguments of NewBarSourceFunc; a source reads the fields it needs (yfinance the
// timing, Tiingo the key). Key is passed in by the caller (this package reads no environment) and PerPair is
// the time allowed for one pair.
type BarConfig struct {
	Key     string
	PerPair time.Duration
}

// NewBarSourceFunc is the constructor of a bar source (internal/sources/yfinance.New).
type NewBarSourceFunc func(BarConfig) (BarSource, error)

// The codes of BarUnanswered.Code.
const (
	BarCodeRateLimited   = "rate_limited"
	BarCodeNoData        = "no_data"
	BarCodeNetwork       = "network"
	BarCodeTimeout       = "timeout"
	BarCodeSourceChanged = "source_changed"
	BarCodeCacheError    = "cache_error"
)

// SeriesKind names what an adapter fetches: daily bars, an FX rate or a data series.
type SeriesKind string

// The kinds of SeriesRequest.
const (
	KindBar    SeriesKind = "bar"
	KindFX     SeriesKind = "fx"
	KindSeries SeriesKind = "series"
)

// SeriesRequest asks for one series over the inclusive day range From to To. Key is the key our storage
// uses (a symbol for a bar, a pair for an FX rate, a series id for a series); the identifier of the key at
// the source is the adapter's own business.
type SeriesRequest struct {
	Kind SeriesKind
	Key  string
	From contracts.Day
	To   contracts.Day
	// Basis asks for the adjusted_last series of a bar key instead of the trades one; empty means trades.
	Basis string
	// Adjusted asks for the adjusted close of each bar (Row.Values "adj_close") and Actions for the dividends and
	// splits of the range (rows with Values "action" = "dividend" or "split" and "value" = the amount or ratio).
	Adjusted bool
	Actions  bool
}

// BasisAdjusted is the SeriesRequest.Basis of the adjusted_last series.
const BasisAdjusted = "adjusted_last"

// Row is one fetched day in our storage format. Values holds decimal text under "open", "high", "low",
// "close" and "volume" for a bar or an FX rate, and under "value" for a series; a key is absent when the
// source gave none. Status is "ok" or "no_value" (a day the source has no number for). Unit, Currency and
// Revision are the series metadata as the source gives them; RealtimeStart and RealtimeEnd are the vintage
// of a series point, empty meaning Day.
type Row struct {
	Kind          SeriesKind
	Key           string
	Day           contracts.Day
	Values        map[string]string
	Status        string
	Unit          string
	Currency      string
	Revision      string
	RealtimeStart contracts.Day
	RealtimeEnd   contracts.Day
	Source        string
	FetchedAt     time.Time
}

// Adapter is the one interface every source sits behind. Fetch makes one request for the whole range where
// the source supports a range, never one per day. It returns ErrNotServed (wrapped or not) when the source
// has no identifier for the key, and contracts.TypedError values for every other failure; no text holds a
// key or an address.
type Adapter interface {
	// Name is the source name written to Row.Source and used in the rank configuration.
	Name() string
	Fetch(ctx context.Context, req SeriesRequest) ([]Row, error)
}

// ErrNotServed means the adapter has no identifier for the requested key, so it was never asked.
var ErrNotServed = errors.New("sources: key not served by this adapter")

// ThirteenFSource reads the 13F filings of one manager (a CIK, 1 to 10 digits). It returns
// contracts.TypedError values only, and no text holds a response body or the User-Agent.
type ThirteenFSource interface {
	// ListFilings returns the 13F-HR, 13F-HR/A, 13F-NT and 13F-NT/A filings of the CIK, oldest filing day first.
	ListFilings(ctx context.Context, cik string) ([]ThirteenFFiling, error)
	// FetchFiling returns the cover and every holding row of one filing; accession is as SEC writes it
	// (0001193125-26-463399). A notice, or a filing without an information table, has no rows.
	FetchFiling(ctx context.Context, cik, accession string) (ThirteenFDocument, error)
}

// ThirteenFConfig holds the arguments of NewThirteenFFunc. UserAgent is passed in by the caller; this
// package reads no environment. DataURL serves the submissions documents, ArchiveURL the filing folders.
type ThirteenFConfig struct {
	DataURL    string
	ArchiveURL string
	UserAgent  string
	Clock      clock.Clock
}

// NewThirteenFFunc is the constructor of the 13F source (internal/sources/sec.NewThirteenF).
type NewThirteenFFunc func(ThirteenFConfig) (ThirteenFSource, error)

// ThirteenFFiling is one listed filing. Period is the report period of the filing, FilingDate the day it
// was filed and AcceptedAt the acceptance instant; a value SEC does not give is left zero.
type ThirteenFFiling struct {
	Accession  string
	Form       string
	Period     contracts.Day
	FilingDate contracts.Day
	AcceptedAt time.Time
}

// ThirteenFCover is the cover and summary page of a filing. AmendmentNo is 0 and AmendmentType empty for
// an original; else AmendmentType is "NEW HOLDINGS" or "RESTATEMENT". TableValueTotal is in US dollars:
// a filing filed before 2023-01-03 states thousands, and the source multiplies it by 1000.
// The totals are zero for a filing without a summary page.
type ThirteenFCover struct {
	SubmissionType  string
	Period          contracts.Day
	IsAmendment     bool
	AmendmentNo     int
	AmendmentType   string
	ReportType      string
	ManagerName     string
	TableEntryTotal int
	TableValueTotal int64
	OtherManagers   []ThirteenFManager
}

// ThirteenFManager is one entry of the list of other included managers; Seq is the number the holding
// rows refer to. A filer may give only some of Name, CIK and FileNumber.
type ThirteenFManager struct {
	Seq        int
	Name       string
	CIK        string
	FileNumber string
}

// ThirteenFRow is one holding row as filed, except that ValueUSD is always in US dollars (see
// ThirteenFCover); Amount counts shares or principal
// as AmountType says ("SH" or "PRN"); PutCall is "", "Put" or "Call". OtherManagers are Seq numbers.
type ThirteenFRow struct {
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

// ThirteenFDocument is one fetched filing. Note is empty unless a part of the filing that does not affect the
// holdings could not be read and was dropped; it names the field, the dropped text of the filing (at most 40
// characters) and the number of rows.
type ThirteenFDocument struct {
	Cover     ThirteenFCover
	Rows      []ThirteenFRow
	FetchedAt time.Time
	Note      string
}
