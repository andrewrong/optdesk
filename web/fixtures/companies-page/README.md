# companies_page fixtures

`ok.json` is the base. `stale.json` is no longer a file: `web/test/pages/companies/companiesPatches.ts` builds it
from `ok.json` (new `generated_at`, new `stale.text`). `gap.json` is only 6% like `ok.json` and stays;
`bad-version.json` stays because `internal/contracts` reads it. The patched stale case is checked by
`validateCompaniesPage` in `companiesPage.test.tsx`, not by the Go schema check.
