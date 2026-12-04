// Collects the page exceptions and console errors of a browser page, and prints them with the failure
// of a test so that the CI log says why a page did not render.
type Listener = (arg: never) => void

export interface ErrorSource {
  on(event: string, handler: Listener): unknown
}

interface ConsoleLike {
  type(): string
  text(): string
}

export async function withBrowserErrors(page: ErrorSource, run: () => Promise<void>): Promise<void> {
  const seen: string[] = []
  page.on('pageerror', ((err: Error) => {
    const first = (err.stack ?? '').split('\n')[0] ?? ''
    seen.push(`pageerror: ${err.message}${first && first !== err.message ? ` (${first})` : ''}`)
  }) as Listener)
  page.on('console', ((msg: ConsoleLike) => {
    if (msg.type() === 'error') seen.push(`console error: ${msg.text()}`)
  }) as Listener)
  try {
    await run()
  } catch (e) {
    if (seen.length === 0) throw e
    const base = e instanceof Error ? e : new Error(String(e))
    base.message = `${base.message}\n\nBrowser errors:\n${seen.join('\n')}`
    console.error(base.message)
    throw base
  }
}
