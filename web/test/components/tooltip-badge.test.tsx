import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { Badge } from '@/components/ui/badge'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

class NoopObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
;(globalThis as { ResizeObserver?: unknown }).ResizeObserver ??= NoopObserver

let root: Root | null = null
let host: HTMLElement
async function show(node: ReactNode) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(node)
  })
}
afterEach(async () => {
  await act(async () => root?.unmount())
  host.remove()
})

describe('tooltip', () => {
  // covers: A3
  it('uses the 12px text class', async () => {
    await show(
      <TooltipProvider>
        <Tooltip open>
          <TooltipTrigger>t</TooltipTrigger>
          <TooltipContent>hint</TooltipContent>
        </Tooltip>
      </TooltipProvider>,
    )
    const content = document.body.querySelector('[data-slot="tooltip-content"]')
    expect(content).not.toBeNull()
    expect(content?.className).toContain('text-[12px]')
    expect(content?.className).not.toMatch(/(^|\s)text-xs(\s|$)/)
  })
})

describe('badge tier variants', () => {
  // covers: A3
  it.each([
    ['tier-fit', 'bg-tier-fit-soft', 'text-tier-fit'],
    ['tier-check', 'bg-tier-check-soft', 'text-tier-check'],
    ['tier-grey', 'bg-tier-grey-soft', 'text-tier-grey'],
  ] as const)('%s uses its tier tokens', async (variant, bg, text) => {
    await show(<Badge variant={variant as never}>x</Badge>)
    const el = host.querySelector('[data-slot="badge"]')
    expect(el?.className).toContain(bg)
    expect(el?.className).toContain(text)
  })
})
