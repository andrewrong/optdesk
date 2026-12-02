// Package yfinance is the adapter of sources.BarSource that asks the RefBars and RefEarnings calls of
// pyside (S1 of docs/design/base-data-page.md) through a call func the caller passes. It holds no Python and no
// address of the outside service; it is the only place that splits a bar request into batches (S6).
package yfinance
