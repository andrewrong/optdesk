package optioncandidates

import (
	"errors"
	"math/big"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/compute"
)

type manifest struct {
	Version  int    `toml:"version"`
	ID       string `toml:"id"`
	Schedule struct {
		Calendar         string `toml:"calendar"`
		Anchor           string `toml:"anchor"`
		Zone             string `toml:"zone"`
		Offset           string `toml:"offset"`
		RunBound         string `toml:"run_bound"`
		RestartSensitive bool   `toml:"restart_sensitive"`
	} `toml:"schedule"`
	Params struct {
		MinDTE               int    `toml:"min_dte"`
		MaxDTE               int    `toml:"max_dte"`
		MinBidSize           int    `toml:"min_bid_size"`
		MaxSpread            string `toml:"max_spread"`
		WideSpreadMax        string `toml:"wide_spread_max"`
		SpreadAbsOk          string `toml:"spread_abs_ok"`
		MinOpenInterest      int    `toml:"min_open_interest"`
		DivGuardFactor       string `toml:"div_guard_factor"`
		MaxRateAgeDays       int    `toml:"max_rate_age_days"`
		MaxEventAgeSessions  int    `toml:"max_event_age_sessions"`
		MinReportGapDays     int    `toml:"min_report_gap_days"`
		EarningsBeforeExpiry string `toml:"earnings_before_expiry"`
		MaxQuoteAgeMinutes   int    `toml:"max_quote_age_minutes"`
		SanityTolerancePct   string `toml:"sanity_tolerance_pct"`

		AllowMissingOpenInterest bool   `toml:"allow_missing_open_interest"`
		BandDeltaMin             string `toml:"band_delta_min"`
		BandOTMMinPct            string `toml:"band_otm_min_pct"`
		BandOTMMaxPct            string `toml:"band_otm_max_pct"`
	} `toml:"params"`
	Source sourceParams `toml:"source"`
	Need   []needRow    `toml:"need"`
}

// needRow is one [[need]] row of job.toml.
type needRow struct {
	Strategy string   `toml:"strategy"`
	Group    string   `toml:"group"`
	Rights   []string `toml:"rights"`
	Ref      string   `toml:"ref"`
	Low      string   `toml:"low"`
	High     string   `toml:"high"`
	Expiry   string   `toml:"expiry"`
}

// slot is the checked [schedule] table as plain values.
type slot struct {
	calendar, anchor, zone string
	offset, runBound       time.Duration
	restartSensitive       bool
}

// parseManifest reads the embedded job.toml; errors name the key and never a value.
func parseManifest(b []byte) (manifest, slot, compute.CandidateParams, error) {
	var m manifest
	if err := toml.Unmarshal(b, &m); err != nil || m.ID == "" {
		return m, slot{}, compute.CandidateParams{}, errors.New("optioncandidates: manifest is invalid")
	}
	s := m.Schedule
	off, err1 := time.ParseDuration(s.Offset)
	bound, err2 := time.ParseDuration(s.RunBound)
	if err1 != nil || err2 != nil || s.Calendar == "" || s.Anchor == "" {
		return m, slot{}, compute.CandidateParams{}, errors.New("optioncandidates: manifest: schedule is invalid")
	}
	p := m.Params
	if p.MinDTE < 0 || p.MaxDTE < p.MinDTE || p.MaxSpread == "" || p.DivGuardFactor == "" {
		return m, slot{}, compute.CandidateParams{}, errors.New("optioncandidates: manifest: params are invalid")
	}
	if p.EarningsBeforeExpiry == "" {
		p.EarningsBeforeExpiry = "block"
	}
	if p.EarningsBeforeExpiry != "block" && p.EarningsBeforeExpiry != "mark" {
		return m, slot{}, compute.CandidateParams{}, errors.New("optioncandidates: manifest: params.earnings_before_expiry is invalid")
	}
	return m, slot{s.Calendar, s.Anchor, s.Zone, off, bound, s.RestartSensitive}, compute.CandidateParams{
		MinDTE: p.MinDTE, MaxDTE: p.MaxDTE, MinBidSize: p.MinBidSize, MaxSpread: p.MaxSpread, WideSpreadMax: p.WideSpreadMax, SpreadAbsOk: p.SpreadAbsOk,
		MinOpenInterest: p.MinOpenInterest, DivGuardFactor: p.DivGuardFactor, MaxRateAgeDays: p.MaxRateAgeDays,
		MaxEventAgeSessions: p.MaxEventAgeSessions, MinReportGapDays: p.MinReportGapDays,
		EarningsBeforeExpiry: p.EarningsBeforeExpiry,
		MaxQuoteAgeMinutes:   p.MaxQuoteAgeMinutes, SanityTolerancePct: p.SanityTolerancePct,
		AllowMissingOpenInterest: p.AllowMissingOpenInterest, BandDeltaMin: p.BandDeltaMin,
		BandOTMMinPct: p.BandOTMMinPct, BandOTMMaxPct: p.BandOTMMaxPct,
	}, nil
}

// checkSource names the key of [source] that is wrong, never its value.
func checkSource(src sourceParams) error {
	if src.OpenMinRatio <= 0 || src.OpenMinRatio > 1 {
		return errors.New("optioncandidates: manifest: source.open_min_ratio is invalid")
	}
	if r, ok := new(big.Rat).SetString(src.NeedHigh); src.NeedHigh == "" || !ok || r.Sign() <= 0 {
		return errors.New("optioncandidates: manifest: source.need_high is invalid")
	}
	if src.OILookbackSessions < 1 {
		return errors.New("optioncandidates: manifest: source.oi_lookback_sessions is invalid")
	}
	return nil
}
