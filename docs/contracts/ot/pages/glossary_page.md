# glossary_page

Route `glossary`, name `glossary_page`, schema `page.glossary_page.v1`, order 200.

The glossary of the terms and abbreviations the pages show: the wording rules at the top, then the terms grouped by
category (期权, 报价与流动性, 宏观利率, 信用与金融条件, 流动性与准备金, 账户与资金). Each term has its spelling, Chinese name,
full name, meaning and how optdesk uses it (page, rule, threshold). The data is `internal/pages/glossary_page/terms.toml`;
`glossary_page.Terms()` and `glossary_page.Allowed(word)` give it, read-only, to the wording tests of other pages.
The page reads no store and no series. Web: `web/src/pages/glossary`, link 术语表 in the 系统 menu of TopNav.
