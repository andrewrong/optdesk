package today_page

type linkVM struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type cardVM struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
	Note  string `json:"note"`
	Tone  string `json:"tone"`
}

type summaryVM struct {
	Sentence string   `json:"sentence"`
	Cards    []cardVM `json:"cards"`
}

type headVM struct {
	Title    string `json:"title"`
	Sentence string `json:"sentence"`
	Reason   string `json:"reason"`
}

type envRowVM struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Value  string `json:"value"`
	Change string `json:"change"`
	Effect string `json:"effect"`
	Text   string `json:"text"`
}

type environmentVM struct {
	headVM
	Rows []envRowVM `json:"rows"`
	Link linkVM     `json:"link"`
}

type sectorRowVM struct {
	Name  string `json:"name"`
	Text  string `json:"text"`
	Up    bool   `json:"up"`
	Width string `json:"width"`
}

type sectorsVM struct {
	headVM
	Rows     []sectorRowVM `json:"rows"`
	Footnote string        `json:"footnote"`
}

type cellVM struct {
	Title string `json:"title"`
	Band  string `json:"band"`
}

type trendRowVM struct {
	Name  string   `json:"name"`
	Cells []cellVM `json:"cells"`
	State string   `json:"state"`
	Tone  string   `json:"tone"`
	Near  string   `json:"near"`
}

type legendVM struct {
	Band string `json:"band"`
	Text string `json:"text"`
}

type trendVM struct {
	headVM
	Heads    []string     `json:"heads"`
	Rows     []trendRowVM `json:"rows"`
	Legend   []legendVM   `json:"legend"`
	Footnote string       `json:"footnote"`
	Link     linkVM       `json:"link"`
}

type macroVM struct {
	Environment environmentVM `json:"environment"`
	Sectors     sectorsVM     `json:"sectors"`
	Trend       trendVM       `json:"trend"`
}

type changeRowVM struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Move string `json:"move"`
	Tone string `json:"tone"`
	What string `json:"what"`
	Note string `json:"note"`
	Path string `json:"path"`
}

type changesVM struct {
	headVM
	Rows     []changeRowVM `json:"rows"`
	Footnote string        `json:"footnote"`
}

type nearRowVM struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Price    string `json:"price"`
	Distance string `json:"distance"`
	Width    string `json:"width"`
}

type nearestVM struct {
	headVM
	Rows     []nearRowVM `json:"rows"`
	Footnote string      `json:"footnote"`
	Link     linkVM      `json:"link"`
}

type companyVM struct {
	Changes changesVM `json:"changes"`
	Nearest nearestVM `json:"nearest"`
}

type itemVM struct {
	Tag    string `json:"tag"`
	Tone   string `json:"tone"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type accountVM struct {
	headVM
	Items []itemVM `json:"items"`
	Link  linkVM   `json:"link"`
}

type comingRowVM struct {
	Date string `json:"date"`
	Text string `json:"text"`
	Note string `json:"note"`
}

type comingVM struct {
	headVM
	Rows []comingRowVM `json:"rows"`
}

type dataVM struct {
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}

// pageVM is page.today_page.v1. The order of the blocks is the order of the page.
type pageVM struct {
	Schema        string    `json:"schema"`
	SchemaVersion int       `json:"schema_version"`
	RunID         string    `json:"run_id"`
	BuiltAt       string    `json:"built_at"`
	Title         string    `json:"title"`
	DateText      string    `json:"date_text"`
	Summary       summaryVM `json:"summary"`
	Macro         macroVM   `json:"macro"`
	Company       companyVM `json:"company"`
	Account       accountVM `json:"account"`
	Coming        comingVM  `json:"coming"`
	Data          dataVM    `json:"data"`
}
