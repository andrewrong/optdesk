package company_page

// The view model of page.company_page.v1; the blocks are in the order of the design.

type pageVM struct {
	Schema        string      `json:"schema"`
	SchemaVersion int         `json:"schema_version"`
	RunID         string      `json:"run_id"`
	BuiltAt       string      `json:"built_at"`
	Company       *companyVM  `json:"company"`
	Choices       []choiceVM  `json:"choices"`
	Header        *headerVM   `json:"header"`
	Summary       *summaryVM  `json:"summary"`
	Health        *healthVM   `json:"health"`
	Price         *priceVM    `json:"price"`
	Cash          *cashVM     `json:"cash"`
	Quarters      *quartersVM `json:"quarters"`
	Position      *positionVM `json:"position"`
	Puts          *putsVM     `json:"puts"`
	Sources       *sourcesVM  `json:"sources"`
	Gaps          []gapVM     `json:"gaps"`
}

type companyVM struct {
	Key      string `json:"key"`
	Symbol   string `json:"symbol"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

type choiceVM struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Path  string `json:"path"`
}

type gapVM struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

type linkVM struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type headerVM struct {
	Title     string `json:"title"`
	PriceText string `json:"price_text"`
}

type tagVM struct {
	Text string `json:"text"`
	Tone string `json:"tone"`
}

type cardVM struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
	Note  string `json:"note"`
}

type summaryVM struct {
	Tags     []tagVM  `json:"tags"`
	Sentence string   `json:"sentence"`
	Cards    []cardVM `json:"cards"`
}

type itemVM struct {
	Key   string `json:"key"`
	State string `json:"state"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

type aspectVM struct {
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Segments  []string `json:"segments"`
	CountText string   `json:"count_text"`
	Summary   string   `json:"summary"`
	Items     []itemVM `json:"items"`
}

type healthVM struct {
	Title    string     `json:"title"`
	Sentence string     `json:"sentence"`
	Reason   string     `json:"reason"`
	Aspects  []aspectVM `json:"aspects"`
	Footnote string     `json:"footnote"`
}

// zoneVM is one zone of the price axis; Left and Right are percentages of the axis, as text.
type zoneVM struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Range string `json:"range"`
	Left  string `json:"left"`
	Right string `json:"right"`
}

type markVM struct {
	Label string `json:"label"`
	Left  string `json:"left"`
}

type chartVM struct {
	Aria  string   `json:"aria"`
	Zones []zoneVM `json:"zones"`
	Heavy markVM   `json:"heavy"`
	Close markVM   `json:"close"`
}

type priceVM struct {
	Title    string   `json:"title"`
	Sentence string   `json:"sentence"`
	Reason   string   `json:"reason"`
	Chart    *chartVM `json:"chart"`
	Footnote string   `json:"footnote"`
	Link     *linkVM  `json:"link"`
}

// cashRowVM is one bar; Width is a percentage of the longest, as text.
type cashRowVM struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Note  string `json:"note"`
	Value string `json:"value"`
	Width string `json:"width"`
}

type cashVM struct {
	Title    string      `json:"title"`
	Sentence string      `json:"sentence"`
	Reason   string      `json:"reason"`
	Rows     []cashRowVM `json:"rows"`
	Footnote string      `json:"footnote"`
	Note     string      `json:"note"`
}

// barVM is one quarter; the heights are percentages of the tallest bar, as text.
type barVM struct {
	Label         string `json:"label"`
	RevenueText   string `json:"revenue_text"`
	RevenueHeight string `json:"revenue_height"`
	IncomeText    string `json:"income_text"`
	IncomeHeight  string `json:"income_height"`
	Latest        bool   `json:"latest"`
}

type quartersVM struct {
	Title    string  `json:"title"`
	Sentence string  `json:"sentence"`
	Reason   string  `json:"reason"`
	Bars     []barVM `json:"bars"`
	Footnote string  `json:"footnote"`
	Link     *linkVM `json:"link"`
}

type sourcesVM struct {
	Title string   `json:"title"`
	Lines []string `json:"lines"`
	Link  *linkVM  `json:"link"`
}

// exposureBarVM is one bar of the family share; Stock and Added are percentages of the bar, as text.
type exposureBarVM struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Text  string `json:"text"`
	Stock string `json:"stock"`
	Added string `json:"added"`
}

type positionVM struct {
	Title    string          `json:"title"`
	Sentence string          `json:"sentence"`
	Reason   string          `json:"reason"`
	Bars     []exposureBarVM `json:"bars"`
	Footnote string          `json:"footnote"`
	Notes    []string        `json:"notes"`
}

// putRowVM is one short put; Tone says whether the zone text is good.
type putRowVM struct {
	Contract string `json:"contract"`
	Mark     string `json:"mark"`
	Premium  string `json:"premium"`
	Yield    string `json:"yield"`
	Below    string `json:"below"`
	Zone     string `json:"zone"`
	Tone     string `json:"tone"`
}

type putsVM struct {
	Title    string     `json:"title"`
	Sentence string     `json:"sentence"`
	Reason   string     `json:"reason"`
	Columns  []string   `json:"columns"`
	Rows     []putRowVM `json:"rows"`
	Footnote string     `json:"footnote"`
	Link     *linkVM    `json:"link"`
}
