# household_page fixtures

`ok.json` is the base and stays as a file. `stale.json` stays because no web test reads it, so it is outside the
patch-over-base merge. `gap.json` and `family.json` differ too much from `ok.json` to patch and stay;
`bad-version.json` stays because `internal/contracts` reads it.
