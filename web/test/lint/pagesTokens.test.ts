// @vitest-environment node
import { ESLint } from 'eslint'
import { beforeAll, describe, expect, it } from 'vitest'

const root = new URL('../../', import.meta.url).pathname

// Starting ESLint (loading the config and the plugins) can take longer than the default 5 s on a busy
// machine, so the whole file shares one instance, started in beforeAll, and gets a longer limit.
const slowLintMs = 60_000
let eslint: ESLint

async function messages(source: string, filePath: string): Promise<string[]> {
  const [result] = await eslint.lintText(source, { filePath: `${root}${filePath}` })
  return (result?.messages ?? []).map((m) => m.message)
}

describe('page styling lint', { timeout: slowLintMs }, () => {
  beforeAll(async () => {
    eslint = new ESLint({ cwd: root })
    // The config and the parser load on first use, so lint one page file here.
    await messages('export {}\n', 'src/pages/sample/warmup.ts')
  }, slowLintMs)

  // covers: A1
  it('reports a hex colour and an arbitrary pixel class in a page', async () => {
    const source = `export const Sample = () => <div className="h-[360px]" style={{ color: '#4e79a7' }} />\n`
    const found = await messages(source, 'src/pages/sample/Sample.tsx')
    expect(found.filter((m) => m.startsWith('[theme-token]'))).toHaveLength(2)
  })

  // covers: A1
  it('reports an rgb colour literal in a page', async () => {
    const source = `export const c = 'rgb(1, 2, 3)'\n`
    const found = await messages(source, 'src/pages/sample/colour.ts')
    expect(found.some((m) => m.startsWith('[theme-token]'))).toBe(true)
  })

  it('accepts a theme token and a scale class', async () => {
    const source = `export const Sample = () => <div className="h-90 text-sm" style={{ color: 'var(--primary)' }} />\n`
    expect(await messages(source, 'src/pages/sample/Sample.tsx')).toEqual([])
  })

  it('leaves components/ui exempt', async () => {
    const source = `export const x = 'ring-[3px] #ffffff'\n`
    expect(await messages(source, 'src/components/ui/sample.ts')).toEqual([])
  })

  it('lints the real pages tree clean', async () => {
    const results = await eslint.lintFiles(['src/pages/**/*.{ts,tsx}'])
    const bad = results.flatMap((r) => r.messages.filter((m) => m.message.startsWith('[theme-token]')).map((m) => `${r.filePath}:${m.line}`))
    expect(bad).toEqual([])
  })
})
