// The manual re-capture buttons (R-optdesk-185): one per underlying and one per market. A button is disabled while its
// request is queued or running and shows done/total keys; a refused or failed request shows the Chinese reason the
// server wrote. While a request is open the page asks for its data every 5 seconds, and once more when it ends.
import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import type { RecaptureState } from '@/generated/option_candidates_page.v2'
import { RecaptureError, postRecapture } from '@/shell/recapture'
import { requestRefetch } from '@/shell/refetch'

export type { RecaptureState }

const REASONS: Record<number, string> = {
  409: '已有一个重抓请求在进行，请等它结束后再试',
  422: '请求的标的或市场无法识别，未提交',
  503: '重抓服务暂时不可用，请稍后再试',
}
const NETWORK_REASON = '网络连接失败，请检查网络后再试'

function FailReason({ error }: { error: unknown }) {
  const status = error instanceof RecaptureError ? error.status : 0
  if (status === 403) {
    return (
      <>
        需要先登录 owner：<a href="/owner-login" className="underline">去登录</a>
      </>
    )
  }
  if (status === 0) return <>{NETWORK_REASON}</>
  return <>{REASONS[status] ?? '提交失败，请稍后再试'}</>
}

const POLL_MS = 5000
const keyOf = (market: string, symbol: string) => `${market}:${symbol}`
const isOpen = (s: RecaptureState) => s.state === 'queued' || s.state === 'running'

type Ctx = { states: Map<string, RecaptureState>; post: (market: string, symbol: string) => Promise<void> }
const RecaptureContext = createContext<Ctx>({ states: new Map(), post: async () => {} })

export function RecaptureProvider({
  states,
  post = postRecapture,
  refetch = requestRefetch,
  children,
}: {
  states: readonly RecaptureState[]
  post?: (market: string, symbol: string) => Promise<void>
  refetch?: () => void
  children: ReactNode
}) {
  const open = states.some(isOpen)
  const was = useRef(false)
  useEffect(() => {
    if (was.current && !open) refetch()
    was.current = open
    if (!open) return undefined
    const id = setInterval(refetch, POLL_MS)
    return () => clearInterval(id)
  }, [open, refetch])
  const byKey = new Map(states.map((s) => [keyOf(s.market, s.symbol), s]))
  return (
    <RecaptureContext.Provider
      value={{
        states: byKey,
        post: async (market, symbol) => {
          await post(market, symbol)
          refetch()
        },
      }}
    >
      {children}
    </RecaptureContext.Provider>
  )
}

export function RecaptureButton({ market, symbol }: { market: string; symbol: string }) {
  const { states, post } = useContext(RecaptureContext)
  const [posting, setPosting] = useState(false)
  const [failed, setFailed] = useState<{ error: unknown } | null>(null)
  const key = keyOf(market, symbol)
  const state = states.get(key)
  const busy = posting || (state !== undefined && isOpen(state))
  const click = () => {
    setPosting(true)
    setFailed(null)
    post(market, symbol)
      .catch((error: unknown) => setFailed({ error }))
      .finally(() => setPosting(false))
  }
  return (
    <span className="inline-flex flex-wrap items-center gap-2 text-xs" data-recapture-box={key}>
      <Button type="button" size="xs" variant="outline" disabled={busy} onClick={click} data-recapture={key}>
        {symbol === '' ? `重抓${market === 'jp' ? '日股' : '美股'}整个市场` : '重抓'}
      </Button>
      {state && isOpen(state) ? (
        <span data-recapture-progress={key} className="num text-muted-foreground">
          {state.state === 'queued' ? '排队中' : '抓取中'} {state.keys_done}/{state.keys_total}
        </span>
      ) : null}
      {state && state.reason_text ? (
        <span data-recapture-reason={key} className="text-warn">
          {state.reason_text}
        </span>
      ) : null}
      {failed ? (
        <span data-recapture-reason={key}>
          <FailReason error={failed.error} />
        </span>
      ) : null}
    </span>
  )
}
