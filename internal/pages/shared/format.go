package shared

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

// ContractText is the one text of an option contract on every page: "<symbol> <YYYY-MM-DD> put|call <strike>".
// right is put/call or P/C in any case; the strike loses trailing zeros, and a JPY strike has no decimals.
func ContractText(symbol, expiry, right, strike, currency string) string {
	return symbol + " " + expiry + " " + rightWord(right) + " " + strikeText(strike, currency)
}

func rightWord(right string) string {
	switch strings.ToLower(right) {
	case "p", "put":
		return "put"
	case "c", "call":
		return "call"
	}
	return strings.ToLower(right)
}

func strikeText(strike, currency string) string {
	d, err := decimal.NewFromString(strike)
	if err != nil {
		return strike
	}
	if currency == instrumentclass.CurrencyJPY {
		return d.Round(0).String()
	}
	return d.String()
}

// PercentText writes a stored ratio such as "0.361349" as "36.1%": one decimal, no space.
func PercentText(ratio string) (string, error) {
	d, err := decimal.NewFromString(ratio)
	if err != nil {
		return "", fmt.Errorf("percent text %q: %w", ratio, err)
	}
	return d.Mul(decimal.NewFromInt(100)).StringFixed(1) + "%", nil
}

// MoneyText writes an amount with its currency symbol and 2 decimals ("$355,088.29"); JPY has none ("¥5,369").
func MoneyText(amount, currency string) (string, error) {
	d, err := decimal.NewFromString(amount)
	if err != nil {
		return "", fmt.Errorf("money text %q: %w", amount, err)
	}
	places, symbol := int32(2), "$"
	if currency == instrumentclass.CurrencyJPY {
		places, symbol = 0, "¥"
	}
	s := d.StringFixed(places)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, frac, _ := strings.Cut(s, ".")
	out := sign + symbol + GroupDigits(whole)
	if frac != "" {
		out += "." + frac
	}
	return out, nil
}
