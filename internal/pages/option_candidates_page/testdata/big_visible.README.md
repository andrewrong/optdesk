# big_visible.golden.txt (R-optdesk-23)

`big_visible.golden.txt` is the content the web candidates page shows from `short_put_tiers`, extracted in render
order by `visibleOf` (bigfixture_test.go) from the v1 page of `bigScenario` (40 companies x 50 short puts = 2000
tier rows, by_company blocks with 3 shown rows each, evidence fields on every fit and check row), built before any
change of the transfer shape. The last line is the first 4 bytes of the sha256, as a big-endian unsigned decimal, of the rest of the page (everything but `short_put_tiers`).
Later schema versions must reproduce every line. Regenerate only for an intended content change:
`go test ./internal/pages/option_candidates_page -run TestBigVisibleGolden -update-big`.

## Byte composition of short_put_tiers (TestBigByteComposition, run with -v)

Fixture page 7.26 MB, short_put_tiers 6.45 MB (88.8%). The 11-30 page was 18.56 MB with 18.45 MB in the tiers; the
fixture has the same shape at a third of the size, and its stored-table part (about 0.8 MB) is a fixture artifact.

| part | bytes | share of tiers |
| --- | --- | --- |
| all tier rows | 6.29 MB | 97.5% |
| `fields` (expansion fields of fit/check rows) | 5.30 MB | 82.2% |
| repeated `label` texts (34 distinct) | 0.80 MB | 12.5% |
| repeated `hint` texts (20 distinct) | 1.86 MB | 28.8% |
| repeated `gloss` texts (12 distinct) | 1.32 MB | 20.5% |
| `company` per row (web never reads it) | 0.01 MB | 0.2% |

Label, hint and gloss overlap with `fields` (they sit inside field and badge objects); together their repeats are
about 4.0 MB, 62% of the tiers: every distinct text is sent once per row that carries it, so a dictionary plus
references removes almost all of it. Nothing else is unused at row level, so dropping unread fields saves little;
the full rows (whose values differ per row) remain after dedup and are the floor for the v2 size.

## v2 (page.option_candidates_page.v2)

The builder writes v2: badge and field texts once in `badge_defs` / `field_defs` with indexes in the rows, `company`
dropped, and each row keeping only what the web reads of it in its layout (a folded row of the company blocks is
its id and line). The v2 page of this fixture is 1,184,028 bytes (v1 7,258,397); `TestV2ShowsWhatV1Showed` and
`TestBigVisibleGolden` show that the web sees the same content line by line.

`TestFullSizeFirstScreenUnder2MB` scales the fixture to 115 companies, whose v1 `short_put_tiers` (18,543,761
bytes) is at least the 11-30 page's 18.45 MB: v2 sends 1,071,537 bytes of `short_put_tiers`, and with the rest of
the 11-30 page (at most 113,130 bytes) the first-screen response is 1,184,667 bytes, under 2,000,000. The fixture's
own stored table at that size (2.3 MB, every tier row being a stored row) is a fixture artifact the 11-30 page did
not have and is not part of `short_put_tiers`, which is all this change touches.
