import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { fixturePage, pagesWithoutFixture } from '../../e2e/fixture-pages'

const web = resolve(__dirname, '..', '..')
const dirs = (root: string) =>
  readdirSync(root, { withFileTypes: true })
    .filter((e) => e.isDirectory())
    .map((e) => e.name)
    .sort()

describe('render fixture ratchet', () => {
  // covers: A2
  it('names a page that has no fixture and is not on the pending list', () => {
    expect(pagesWithoutFixture(['alpha', 'beta', 'gamma'], ['alpha'], ['beta'])).toEqual(['gamma'])
  })

  it('accepts a page with a fixture or on the pending list', () => {
    expect(pagesWithoutFixture(['alpha', 'beta'], ['alpha'], ['beta'])).toEqual([])
  })

  it('holds for the pages of web/src/pages with the committed list', () => {
    const pending = JSON.parse(readFileSync(resolve(web, 'e2e/pages-without-fixture.json'), 'utf8')) as string[]
    const pages = dirs(resolve(web, 'src/pages'))
    const fixtures = dirs(resolve(web, 'fixtures')).filter((d) => existsSync(resolve(web, 'fixtures', d, 'ok.json')))
    const covered = fixtures.map((f) => fixturePage[f] ?? '?' + f)
    expect(covered.filter((c) => c.startsWith('?'))).toEqual([]) // every fixture dir is mapped
    expect(pagesWithoutFixture(pages, covered, pending)).toEqual([])
    // the list only shrinks: no entry may name a missing page or a page that has a fixture now
    expect(pending.filter((p) => !pages.includes(p) || covered.includes(p))).toEqual([])
  })
})
