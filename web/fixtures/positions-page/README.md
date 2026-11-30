# positions_page fixtures

`ok.json` is the base. The stale and gap cases are no longer files: `web/test/pages/positions/positionsPatches.ts`
builds them from `ok.json` with the helpers in `web/test/support/fixturePatch.ts`. `bad-version.json` stays because
`internal/contracts` reads it.

Schema check: the Go `TestFixturesValidate` used to check `stale.json` and `gap.json` against
`page.positions_page.v4.json`. Now only `ok.json` and `bad-version.json` go through that check. The patched stale and
gap payloads are checked only by the web validator (`validatePositionsPage`, in `PositionsPage.test.tsx`), so a
schema change to the stale/gap shapes (`missing_quote` cells, `trades.gap`) has to be caught there.
