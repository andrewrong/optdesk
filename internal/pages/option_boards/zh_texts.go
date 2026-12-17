package option_boards

// The Chinese texts of the live refresh: the price line of the stock page and the pull times of the refresh notice
// (owner 12-17). Constants only; the notice is composed in cmd/ot/live_spot.go from the format strings.
const (
	// ZhSpotLabel opens the price text of a live price and ZhLiveMark closes it after the pull time.
	ZhSpotLabel = "现价 "
	ZhLiveMark  = " 实时"
	// ZhNoticeJoin joins the pull times to the notice; ZhClauseJoin joins the clauses of the pull times.
	ZhNoticeJoin = "；"
	ZhClauseJoin = "，"
	// ZhPullFull is a pull time (full date and seconds) and the same instant in Tokyo.
	ZhPullFull = "%s 拉取（东京 %s）"
	// ZhLiveOpt is the option pull time; ZhLiveOptRange adds the oldest reused rows.
	ZhLiveOpt      = "实时：期权 %s"
	ZhLiveOptRange = "实时：期权最晚 %s，复用较早拉取的行，最早 %s"
	// ZhSpotNone says the price was not pulled; the page keeps the cached price.
	ZhSpotNone = "股价未更新，仍显示缓存股价"
	// ZhSpotSame is a price pulled with the options; ZhSpotAt one pulled at another time.
	ZhSpotSame = "股价 %s 同时拉取"
	ZhSpotAt   = "股价 %s %s"
)
