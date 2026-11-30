# advice_page fixtures

All four files stay. `stale.json` is 97% like `ok.json` but no web test reads it, so it is outside the
patch-over-base merge; `gap.json` is only 28% like `ok.json`; `bad-version.json` is read by `internal/contracts`.
