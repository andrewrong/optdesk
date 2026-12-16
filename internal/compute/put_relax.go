package compute

// PutRelax holds the limits of the put rule that a market may relax (keys of [params] in its job toml).
type PutRelax struct {
	// AllowMissingOpenInterest: a put with no open interest captured is marked no_open_interest but not blocked.
	AllowMissingOpenInterest bool
	// EarningsBeforeExpiry: "block" (empty is block) or "mark". Mark lets a row pass the events gate when
	// earnings fall on or before the expiry, and marks it earnings_before_expiry:<date>.
	EarningsBeforeExpiry string
	// The band of the put strategy screen; empty is "0.15", "5" and "15".
	BandDeltaMin, BandOTMMinPct, BandOTMMaxPct string
}
