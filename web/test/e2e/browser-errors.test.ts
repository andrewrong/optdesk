import { EventEmitter } from 'node:events'
import { describe, expect, it } from 'vitest'
import { withBrowserErrors } from '../../e2e/browser-errors'

function fakePage() {
  const emitter = new EventEmitter()
  return {
    emitter,
    page: {
      on: (event: string, handler: (arg: never) => void) => emitter.on(event, handler as (...args: unknown[]) => void),
    },
  }
}

describe('withBrowserErrors', () => {
  it('prints the page exception and console errors in the failure of a shot', async () => {
    // covers: A2
    const { emitter, page } = fakePage()
    const run = withBrowserErrors(page, async () => {
      emitter.emit('pageerror', Object.assign(new Error('o1.default.resolve is not a function'), { stack: 'Error: boom\n at x' }))
      emitter.emit('console', { type: () => 'error', text: () => 'Failed to load resource' })
      emitter.emit('console', { type: () => 'log', text: () => 'harmless log' })
      throw new Error('#fail-closed stayed visible')
    })
    const failure = await run.then(
      () => undefined,
      (e: unknown) => (e as Error).message,
    )
    expect(failure).toContain('#fail-closed stayed visible')
    expect(failure).toContain('o1.default.resolve is not a function')
    expect(failure).toContain('Failed to load resource')
    expect(failure).not.toContain('harmless log')
  })

  it('leaves a passing test alone', async () => {
    const { emitter, page } = fakePage()
    await expect(
      withBrowserErrors(page, async () => {
        emitter.emit('pageerror', new Error('ignored'))
      }),
    ).resolves.toBeUndefined()
  })
})
