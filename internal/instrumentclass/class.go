// Package instrumentclass is the one place that decides what an instrument is (US or Tokyo stock, etf, index,
// option, fx) from its stored kind. The stored kind decides the category; currency, exchange and symbol shape
// never do, except to place a stock-like instrument in a market. It is pure: no I/O, no state.
package instrumentclass

import (
	"fmt"
	"strings"
)

// Kind is the category of an instrument.
type Kind string

// The kinds. The stored text of master.instrument.instrument_type and settings.underlying.kind uses these words.
const (
	KindStock  Kind = "stock"
	KindETF    Kind = "etf"
	KindIndex  Kind = "index"
	KindOption Kind = "option"
	KindFX     Kind = "fx"
)

// Market is where an instrument trades.
type Market string

// The markets.
const (
	MarketUS Market = "US"
	MarketJP Market = "JP"
	MarketEU Market = "EU"
	MarketFX Market = "FX"
)

// Input is what Classify reads. Kind is the stored category: instrument_type, underlying kind, or an account
// sec_type (STK, IND, OPT, CASH).
type Input struct {
	Kind     string
	Currency string
	Exchange string
	Symbol   string
}

// Class is the decision. Calendar is the MIC of the instrument calendar ("" for fx and for a market without one).
// SecType and Exchange are the IBKR contract fields; YahooSymbol is the symbol of the Yahoo vendor.
type Class struct {
	Kind        Kind
	Market      Market
	Calendar    string
	SecType     string
	Exchange    string
	YahooSymbol string
}

var secTypeOfKind = map[Kind]string{
	KindStock: "STK", KindETF: "STK", KindIndex: "IND", KindOption: "OPT", KindFX: "CASH",
}

// ParseKind reads a stored category word or an IBKR secType and returns its kind; empty or unknown is an error.
func ParseKind(s string) (Kind, error) {
	k := Kind(s)
	if _, ok := secTypeOfKind[k]; ok {
		return k, nil
	}
	if k, err := KindOfSecType(s); err == nil {
		return k, nil
	}
	return "", fmt.Errorf("instrumentclass: unknown kind %q", s)
}

// KindOfSecType converts an IBKR secType to a kind (STK is stock).
func KindOfSecType(sec string) (Kind, error) {
	switch sec {
	case "STK":
		return KindStock, nil
	case "IND":
		return KindIndex, nil
	case "OPT":
		return KindOption, nil
	case "CASH":
		return KindFX, nil
	}
	return "", fmt.Errorf("instrumentclass: unknown secType %q", sec)
}

// SecTypeOfKind converts a stored category word to the IBKR secType (an etf is STK).
func SecTypeOfKind(kind string) (string, error) {
	sec, ok := secTypeOfKind[Kind(kind)]
	if !ok {
		return "", fmt.Errorf("instrumentclass: unknown kind %q", kind)
	}
	return sec, nil
}

// Classify decides the class of an instrument. The kind must be known; fx is fx by kind alone. For the other kinds
// the market is JP when the currency is JPY or the exchange is TSEJ, EU for EUR, US for USD or SMART; a currency and
// exchange that say nothing are an error, never a default.
func Classify(in Input) (Class, error) {
	kind, err := ParseKind(in.Kind)
	if err != nil {
		return Class{}, err
	}
	sec := secTypeOfKind[kind]
	if kind == KindFX {
		sym := strings.ReplaceAll(in.Symbol, ".", "")
		return Class{Kind: kind, Market: MarketFX, SecType: sec, Exchange: "IDEALPRO", YahooSymbol: sym + "=X"}, nil
	}
	m, err := marketOf(in)
	if err != nil {
		return Class{}, err
	}
	c := Class{Kind: kind, Market: m, SecType: sec, YahooSymbol: in.Symbol}
	switch m {
	case MarketJP:
		c.Calendar, c.Exchange = "XTKS", "TSEJ"
		if kind == KindStock || kind == KindETF {
			c.YahooSymbol = in.Symbol + ".T"
		}
	case MarketUS:
		c.Calendar, c.Exchange = "XNYS", "SMART"
	case MarketEU, MarketFX: // no calendar of its own; fx returned above
	}
	return c, nil
}

func marketOf(in Input) (Market, error) {
	switch {
	case in.Currency == "JPY" || in.Exchange == "TSEJ":
		return MarketJP, nil
	case in.Currency == "USD":
		return MarketUS, nil
	case in.Currency == "EUR":
		return MarketEU, nil
	case in.Currency == "" && in.Exchange == "SMART":
		return MarketUS, nil
	}
	return "", fmt.Errorf("instrumentclass: cannot place %q in a market (currency %q, exchange %q)", in.Kind, in.Currency, in.Exchange)
}

// ValidateSymbol checks the symbol of an instrument: a stock or etf of the Tokyo market carries no
// dot (the .T suffix is a vendor spelling, see Class.YahooSymbol). An fx pair may have a dot (USD.JPY).
func ValidateSymbol(in Input) error {
	c, err := Classify(in)
	if err != nil {
		return err
	}
	if c.Market == MarketJP && (c.Kind == KindStock || c.Kind == KindETF) && strings.Contains(in.Symbol, ".") {
		return fmt.Errorf("instrumentclass: symbol %q of a JPY instrument has a dot; a Tokyo symbol has no suffix", in.Symbol)
	}
	return nil
}

// CurrencyOfMarket is the currency a market trades in; fx has none.
func CurrencyOfMarket(m Market) (string, bool) {
	switch m {
	case MarketUS:
		return "USD", true
	case MarketJP:
		return "JPY", true
	case MarketEU:
		return "EUR", true
	case MarketFX:
		return "", false
	}
	return "", false
}
