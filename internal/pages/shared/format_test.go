package shared

import "testing"

func TestUnifiedFormats(t *testing.T) {
	t.Parallel()
	t.Run("contract", func(t *testing.T) {
		// covers: A1
		cases := []struct{ sym, exp, right, strike, cur, want string }{
			{"PDD", "2026-12-18", "call", "90", "USD", "PDD 2026-12-18 call 90"},
			{"PDD", "2026-12-18", "C", "90.0", "USD", "PDD 2026-12-18 call 90"},
			{"WDC", "2027-01-15", "put", "200.50", "USD", "WDC 2027-01-15 put 200.5"},
			{"7203", "2027-01-15", "P", "2500.0", "JPY", "7203 2027-01-15 put 2500"},
		}
		for _, c := range cases {
			if got := ContractText(c.sym, c.exp, c.right, c.strike, c.cur); got != c.want {
				t.Errorf("ContractText(%v) = %q, want %q", c, got, c.want)
			}
		}
	})
	t.Run("percent", func(t *testing.T) {
		// covers: A1
		cases := map[string]string{"0.361349": "36.1%", "0.66548": "66.5%", "0": "0.0%", "-0.0225": "-2.3%"}
		for in, want := range cases {
			got, err := PercentText(in)
			if err != nil || got != want {
				t.Errorf("PercentText(%q) = %q, %v; want %q", in, got, err, want)
			}
		}
		if _, err := PercentText("x"); err == nil {
			t.Error("bad input accepted")
		}
	})
	t.Run("money", func(t *testing.T) {
		// covers: A1
		cases := []struct{ in, cur, want string }{
			{"355088.29", "USD", "$355,088.29"},
			{"94.0000", "USD", "$94.00"},
			{"5369", "JPY", "¥5,369"},
			{"-1234.567", "USD", "-$1,234.57"},
		}
		for _, c := range cases {
			got, err := MoneyText(c.in, c.cur)
			if err != nil || got != c.want {
				t.Errorf("MoneyText(%q,%q) = %q, %v; want %q", c.in, c.cur, got, err, c.want)
			}
		}
	})
}
