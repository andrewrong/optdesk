// The glossary page prints the document as given: the title, the wording rules and one table per category.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import * as module from '@/pages/glossary/GlossaryPage'
import type { Payload } from '@/types/glossary_page'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const payload: Payload = {
  schema: 'glossary_page',
  schema_version: 1,
  run_id: 'r1',
  built_at: '2026-12-17T08:00:00Z',
  title: '术语表',
  rules: ['业内常读英文缩写的词保留英文。', '其余一律用中文。'],
  groups: [
    {
      category: '期权',
      terms: [
        { term: 'put', zh: '卖权', full: 'put option', meaning: '含义甲', usage: '用法甲', keep_english: true },
        { term: '年化', zh: '年化收益率', full: 'annualized yield', meaning: '含义乙', usage: '用法乙', keep_english: false },
      ],
    },
    {
      category: '宏观利率',
      terms: [{ term: 'SOFR', zh: '担保隔夜融资利率', full: 'secured overnight financing rate', meaning: '含义丙', usage: '用法丙', keep_english: true }],
    },
  ],
}

let root: Root | null = null
let host: HTMLElement | null = null
async function render() {
  const View = module.registration.page.component as unknown as (p: { payload: Payload }) => React.ReactElement
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host as HTMLElement)
    root.render(<View payload={payload} />)
  })
  return host
}
afterEach(async () => {
  await act(async () => root?.unmount())
  root = null
  host?.remove()
})

describe('glossary page', () => {
  it('TestGlossaryRegistration: the module exports the schema of its document', () => {
    expect(module.registration.schema).toBe('glossary_page')
  })

  it('TestGlossaryRenders: title, rules and a table per category with every column', async () => {
    const el = await render()
    expect(el.querySelector('h1')?.textContent).toBe('术语表')
    expect([...el.querySelectorAll('[data-glossary-rule]')].map((e) => e.textContent)).toEqual(payload.rules)
    expect([...el.querySelectorAll('h2')].map((e) => e.textContent)).toEqual(['期权', '宏观利率'])
    const rows = [...el.querySelectorAll('tbody tr')].map((tr) => [...tr.querySelectorAll('td')].map((td) => td.textContent))
    expect(rows).toEqual([
      ['put', '卖权', 'put option', '含义甲', '用法甲'],
      ['年化', '年化收益率', 'annualized yield', '含义乙', '用法乙'],
      ['SOFR', '担保隔夜融资利率', 'secured overnight financing rate', '含义丙', '用法丙'],
    ])
    expect([...el.querySelectorAll('thead th')].slice(0, 5).map((e) => e.textContent)).toEqual(['写法', '中文', '全称', '含义', '我们怎么用'])
  })
})
