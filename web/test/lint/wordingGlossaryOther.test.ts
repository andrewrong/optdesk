// @vitest-environment node
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

const root = new URL('../../src/pages/', import.meta.url).pathname
const pageDirs = ['macro', 'home', 'heldfamily', 'household', 'risk', 'positions', 'job_console']

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name)
    if (statSync(path).isDirectory()) return sources(path)
    return /\.tsx?$/.test(name) ? [path] : []
  })
}

// A display literal is an attribute value, a JSX string or a template that is English words only: two or more words, no Han.
const attribute = /\b(?:aria-label|title|label|placeholder|alt)="([^"\n]+)"/g
const template = /`([^`$\n]*[A-Za-z]{2,} [A-Za-z]{2,}[^`$\n]*)(?:\$\{|`)/g

describe('hard-coded display text follows the glossary', () => {
  // covers: A3
  it('has no English-only sentence in a non-option page component', () => {
    const found: string[] = []
    for (const dir of pageDirs) {
      for (const file of sources(join(root, dir))) {
        const text = readFileSync(file, 'utf8').replace(/^\s*(\/\/|\*|\/\*).*$/gm, '') // comments are not display text
        for (const re of [attribute, template]) {
          for (const m of text.matchAll(re)) {
            const literal = m[1] ?? ''
            if (/\p{Script=Han}/u.test(literal)) continue
            if (/^[a-z0-9:[\]/ .-]+$/.test(literal)) continue // a class list, not display text
            if (/[A-Za-z]{2,}[ /]+[A-Za-z]{2,}/.test(literal)) found.push(`${file}: ${literal}`)
          }
        }
      }
    }
    expect(found).toEqual([])
  })
})
