package spotrefresh

import (
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	// The zone database is embedded so that a zone name loads on every machine.
	_ "time/tzdata"

	"github.com/pelletier/go-toml/v2"
)

//go:embed job.toml
var manifestBytes []byte

// market is one [[market]] entry.
type market struct {
	Market      string   `toml:"market"`
	Calendar    string   `toml:"calendar"`
	Zone        string   `toml:"zone"`
	LunchBreak  []string `toml:"lunch_break"`
	SpanMinutes int      `toml:"span_minutes"`

	loc          *time.Location
	lunchFrom    time.Duration // offsets from local midnight; both zero without a lunch break
	lunchTo      time.Duration
	hasLunchBrk  bool
	idSuffixText string
}

type manifest struct {
	Version           int      `toml:"version"`
	IntervalMinutes   int      `toml:"interval_minutes"`
	LineCap           int      `toml:"line_cap"`
	Chunk             int      `toml:"chunk"`
	RoundSeconds      int      `toml:"round_seconds"`
	CloseDelayMinutes int      `toml:"close_delay_minutes"`
	Markets           []market `toml:"market"`
}

func parseManifest(data []byte) (manifest, error) {
	var m manifest
	if err := toml.Unmarshal(data, &m); err != nil {
		return manifest{}, fmt.Errorf("spotrefresh: manifest: %w", err)
	}
	if m.IntervalMinutes <= 0 || m.LineCap <= 0 || m.Chunk <= 0 || m.RoundSeconds <= 0 || m.CloseDelayMinutes < 0 {
		return manifest{}, errors.New("spotrefresh: manifest: interval_minutes, line_cap, chunk and round_seconds must be positive")
	}
	if time.Duration(m.RoundSeconds)*time.Second >= time.Duration(m.IntervalMinutes)*time.Minute {
		return manifest{}, errors.New("spotrefresh: manifest: round_seconds must be less than the interval")
	}
	if len(m.Markets) == 0 {
		return manifest{}, errors.New("spotrefresh: manifest needs a [[market]]")
	}
	seen := map[string]bool{}
	for i := range m.Markets {
		mk := &m.Markets[i]
		if err := mk.check(); err != nil {
			return manifest{}, err
		}
		if seen[mk.Market] {
			return manifest{}, fmt.Errorf("spotrefresh: manifest: market %s twice", mk.Market)
		}
		seen[mk.Market] = true
	}
	return m, nil
}

func (mk *market) check() error {
	if mk.Market == "" || mk.Calendar == "" || mk.SpanMinutes <= 0 || mk.SpanMinutes >= 24*60 {
		return errors.New("spotrefresh: manifest: a market needs market, calendar and span_minutes (1 to 1439)")
	}
	loc, err := time.LoadLocation(mk.Zone)
	if err != nil {
		return fmt.Errorf("spotrefresh: manifest: market %s: zone: %w", mk.Market, err)
	}
	mk.loc = loc
	mk.idSuffixText = strings.ToLower(mk.Market)
	if len(mk.LunchBreak) == 0 {
		return nil
	}
	if len(mk.LunchBreak) != 2 {
		return fmt.Errorf("spotrefresh: manifest: market %s: lunch_break is two HHMM values", mk.Market)
	}
	from, err1 := hhmm(mk.LunchBreak[0])
	to, err2 := hhmm(mk.LunchBreak[1])
	if err1 != nil || err2 != nil || to <= from {
		return fmt.Errorf("spotrefresh: manifest: market %s: lunch_break is not two increasing HHMM values", mk.Market)
	}
	mk.lunchFrom, mk.lunchTo, mk.hasLunchBrk = from, to, true
	return nil
}

// hhmm is the offset from midnight of a wall clock written as HHMM.
func hhmm(s string) (time.Duration, error) {
	t, err := time.Parse("1504", s)
	if err != nil || len(s) != 4 {
		return 0, fmt.Errorf("%q is not HHMM", s)
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
}
