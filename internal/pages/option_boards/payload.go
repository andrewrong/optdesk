package option_boards

// The typed payloads of page.option_page.v2 and page.stock_option_page.v3. Money and percentages are
// json.Number of a stored decimal text, never a float. Builders fill these structs and edit none of them.

// stockPayload is page.stock_option_page.v3. Stale is null when the data is fresh.
type stockPayload struct {
	Schema        string         `json:"schema"`
	SchemaVersion int            `json:"schema_version"`
	RunID         string         `json:"run_id"`
	BuildID       string         `json:"build_id"`
	Scope         string         `json:"scope"`
	GeneratedAt   string         `json:"generated_at"`
	DataTimes     []sourceTime   `json:"data_times"`
	RunStatus     string         `json:"run_status"`
	Title         string         `json:"title"`
	Stale         *staleLabel    `json:"stale"`
	Top           topBar         `json:"top"`
	Notice        *string        `json:"notice"`
	SharedGap     *string        `json:"shared_gap"`
	Maps          []priceMap     `json:"maps"`
	Matrix        matrixBlock    `json:"matrix"`
	Cards         []chosenCard   `json:"cards"`
	NoCard        *string        `json:"no_card"`
	Held          []heldItem     `json:"held"`
	Contracts     contractsBlock `json:"contracts"`
	Footer        string         `json:"footer"`
	Refresh       refreshObject  `json:"refresh"`
	VolView       volView        `json:"vol_view"`
}

// volView is the name-level volatility block of the stock page; it is never null.
type volView struct {
	Name     string   `json:"name"`
	Method   string   `json:"method"`
	Rows     []volRow `json:"rows"`
	Coaching string   `json:"coaching"`
}

// volRow is one line of the view: Text is the stored decimal of a ready row, Gap the reason code of a gap row.
type volRow struct {
	Label   string `json:"label"`
	Text    string `json:"text"`
	DataDay string `json:"data_day"`
	Gap     string `json:"gap"`
}

type topBar struct {
	Symbol        string  `json:"symbol"`
	Name          *string `json:"name"`
	Spot          *string `json:"spot"`
	DayChange     *string `json:"day_change"`
	DayTone       *string `json:"day_tone"`
	Quote         *string `json:"quote"`
	IV            *string `json:"iv"`
	Earnings      *string `json:"earnings"`
	Trend         string  `json:"trend"`
	Policy        string  `json:"policy"`
	RefreshExpiry *string `json:"refresh_expiry"`
	RefreshStrike *string `json:"refresh_strike"`
}

type matrixExpiry struct {
	Expiry string `json:"expiry"`
	Text   string `json:"text"`
}

type matrixCell struct {
	Key       string `json:"key"`
	Expiry    string `json:"expiry"`
	Strike    string `json:"strike"`
	YieldText string `json:"yield_text"`
	Premium   string `json:"premium"`
	Delta     string `json:"delta"`
	Volume    string `json:"volume"`
	Shade     string `json:"shade"`
	Star      bool   `json:"star"`
	Out       bool   `json:"out"`
	Thin      bool   `json:"thin"`
	Earnings  bool   `json:"earnings"`
	Chosen    bool   `json:"chosen"`
	Quote     quote  `json:"quote"`
}

type matrixBlock struct {
	Expiries []matrixExpiry `json:"expiries"`
	Strikes  []string       `json:"strikes"`
	Cells    []matrixCell   `json:"cells"`
	Facts    *string        `json:"facts"`
	Legend   string         `json:"legend"`
	Empty    *string        `json:"empty"`
}

type pair struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type chosenCard struct {
	Key       string   `json:"key"`
	Expiry    string   `json:"expiry"`
	Strike    string   `json:"strike"`
	Chosen    bool     `json:"chosen"`
	InMatrix  bool     `json:"in_matrix"`
	Title     string   `json:"title"`
	PassTag   bool     `json:"pass_tag"`
	YieldLine string   `json:"yield_line"`
	Ladder    []pair   `json:"ladder"`
	Advice    string   `json:"advice"`
	Amounts   []string `json:"amounts"`
	Risk      string   `json:"risk"`
	Liquidity string   `json:"liquidity"`
}

type mapMark struct {
	Kind  string `json:"kind"`
	Price string `json:"price"`
	Text  string `json:"text"`
}

type mapBand struct {
	Kind string `json:"kind"`
	Low  string `json:"low"`
	High string `json:"high"`
	Text string `json:"text"`
}

type priceMap struct {
	Expiry      string    `json:"expiry"`
	Heading     string    `json:"heading"`
	Description string    `json:"description"`
	Marks       []mapMark `json:"marks"`
	Bands       []mapBand `json:"bands"`
}

type progress struct {
	Done string  `json:"done"`
	Mark *string `json:"mark"`
	Note string  `json:"note"`
}

type heldItem struct {
	Headline string    `json:"headline"`
	Detail   string    `json:"detail"`
	Account  string    `json:"account"`
	Earned   *string   `json:"earned"`
	Progress *progress `json:"progress"`
}

type contractLine struct {
	Expiry     string   `json:"expiry"`
	ExpiryText string   `json:"expiry_text"`
	Cells      []string `json:"cells"`
	Quote      quote    `json:"quote"`
}

type contractsBlock struct {
	Columns []string       `json:"columns"`
	Rows    []contractLine `json:"rows"`
	Basis   string         `json:"basis"`
	Notes   []string       `json:"notes"`
	Empty   *string        `json:"empty"`
}
