// Package spotrefresh keeps the latest traded price of every watch-list stock and index of a market, refreshed
// once a minute while the market is in session and once more after its close. One job runs per [[market]] of
// job.toml; a market differs from another in the manifest (calendar, zone, lunch break) and the list only.
package spotrefresh
