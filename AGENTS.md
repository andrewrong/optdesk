# Rules for agents working in this repository

optdesk is written in three languages: Go (services and the command line), Python managed by uv
(`pyside/`) and a web front end in TypeScript managed by pnpm (`web/`). The module map is
`docs/design/modules.md`.

## Modules

- The packages are the modules. `docs/design/modules.md` lists each with its paths, its interface
  files, its tests and the modules it depends on. A path belongs to the first row whose glob matches.
- A change edits only the paths of its module, as `docs/design/modules.md` and the `Files:` line of the
  task give them. Needing another file is reported, not edited: name the file and the reason in your
  result note and leave it unchanged.

## Interfaces

- Go: an interface is one file per package, declarations only, with a test of the contract from both sides.
  Python: `pyside/src/optdesk/<module>/api.py`, declarations only (signatures, types, docstrings, no logic),
  tested by `pyside/tests/contracts/test_<module>_api.py`. TypeScript: the generated types and the JSON schema of a page.
- Other modules use a module through its interface and nothing else. Editing an interface file is an
  interface change: do it only when the task has a Design line that calls for it.
- A job's constructor and stores types live in its package; `internal/jobs/api.go` holds only types that two or
  more packages other than `cmd/ot` and the root `internal/jobs` use (enforced by `internal/jobs/api_users_test.go`).
- Code generated from `contracts/` is never edited by hand; a change carries the source and the generated
  output together.

## Size

- A new source file stays under 600 lines. A file over 800 lines is listed with a ceiling in
  `docs/design/ratchet.json` and stays under it; a ceiling is never raised by an agent (the file is owner-only).
  When a change does not fit, report it in your result note; do not split the file yourself.

## Tests

- Write the tests with the code and run the tests relevant to the change (the package or test file you
  touched), not the whole suite each time.
- Tests run in parallel: no shared state between tests, a temporary directory for every file written, no
  port or file at a fixed place (Go: `t.Parallel()` and `t.TempDir()`; Python: `pytest -n auto`).
- A test never sleeps. Time comes from a fake clock in the test kit.
- No test connects to a live broker or places an order. Tests under `pyside/tests/live/` may connect, read-only,
  to the deployed pyside sockets; they are skipped unless `OT_LIVE_PYSIDE=1` and never call an order or any other
  write rpc. A Go test that needs PostgreSQL carries the build tag `pg` and runs only in GitHub CI.
- Python (in `pyside/`): `uv sync --locked`, then `ruff check`, `mypy --strict` and `pytest <path>`. The
  lockfile `pyside/uv.lock` is committed. A dev-only generator under `tools/<name>/` is its own uv project with
  its own committed `uv.lock`; nothing at run time imports it.
- Web: the front end renders data and computes nothing. pnpm is the one package manager (version pinned in the
  `packageManager` field of the root `package.json`); install with `pnpm install --frozen-lockfile`; the
  lockfile `pnpm-lock.yaml` is committed. A change under `web/` must pass `tsc`, `eslint` and `vitest`.
- `go run ./scripts/precheck -fast` runs the fast lint and hygiene checks of CI locally.

## Libraries

- Prefer a mainstream, maintained library over code of our own: one that is widely used, has a stable API,
  a permissive license and few transitive dependencies. Write our own only when no such library fits, and say
  so in your result note ("own implementation, because ..."). Name a new direct dependency there with its
  license. A library that touches secrets, the network or the sandbox needs the owner's word.

## Secrets

- No secrets, API keys, account ids, tokens, broker credentials, chat ids or personal data in code,
  configuration or fixtures.

## Searching code

Use the Grep/Glob tools (they honour .rgignore), not bash grep or find. Read large files in ranges (offset/limit, about 150 lines), not cat dumps.
For a Go package start with `go doc -short <pkg>` or `go list`; for Python read the module's api.py first.
Cap big shell output with `| head -n 80`. Exclude tests (*_test.go, test_*.py, *.test.ts) unless the task is about tests.
