# structures_list fixtures

`ok.json` is the base. `stale.json` is no longer a file: `web/test/pages/structure/structuresPatches.ts` builds it
from `bad-version.json` (the closest kept file, 97%; `ok.json` is 95%) with `schema_version` set back to 1.
`gap.json` is 85% like `ok.json` and stays; `bad-version.json` stays because `internal/contracts` reads it. The
patched stale case is checked by `validateStructuresList` in `StructuresList.test.tsx`, not by the Go schema check.
