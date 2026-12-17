package glossary_page

// The Chinese texts of the page. This is the only file of the package with Chinese text.
const pageTitle = "术语表"

// The categories of terms.toml; the page lists the groups in this order.
const (
	catOption    = "期权"
	catQuote     = "报价与流动性"
	catRates     = "宏观利率"
	catCredit    = "信用与金融条件"
	catLiquidity = "流动性与准备金"
	catAccount   = "账户与资金"
)

// The wording rules printed at the top of the page.
const (
	ruleKeepEnglish = "业内常读英文缩写的词保留英文，如 put、call、Delta、IV、VIX、SOFR、HY OAS、2s10s。"
	ruleOtherZh     = "其余一律用中文；必要时写“中文名（缩写）”。"
	ruleNoBilingual = "页面标题与说明一律中文，不再中英双语。"
)
