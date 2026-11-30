// The structures_list stale case as a patch over fixtures/structures-list/bad-version.json (closest kept file) with schema_version set back to 1.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { withStale, withVersion } from '../../support/fixturePatch'

const read = (name: string) =>
  JSON.parse(
    readFileSync(path.resolve(import.meta.dirname, '../../../fixtures/structures-list', name), 'utf8'),
  )

export const structuresStale = () =>
  withStale(
    withVersion(read('bad-version.json'), 1),
    'Data is stale: no close price, no stored Greeks',
    '2026-11-05T09:30:00+08:00',
  )
