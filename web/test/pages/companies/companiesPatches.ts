// The companies_page stale case as a patch over fixtures/companies-page/ok.json.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { withStale } from '../../support/fixturePatch'

const read = (name: string) =>
  JSON.parse(
    readFileSync(path.resolve(import.meta.dirname, '../../../fixtures/companies-page', name), 'utf8'),
  )

export const companiesOk = () => read('ok.json')

export const companiesStale = () =>
  withStale(
    companiesOk(),
    'Data is out of date: Data time 2026-10-16 20:00 (UTC+8)',
    '2026-10-19T21:00:00+08:00',
  )
