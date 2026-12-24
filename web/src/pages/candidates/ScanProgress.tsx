// The open scan progress bar of each market (R-optdesk-202): captured/planned contracts, percent and the state. While
// any market is scanning the page asks for its data every 5 seconds, and once more when the scan ends.
import { useEffect, useRef } from 'react'
import { Progress } from '@/components/ui/progress'
import type { ScanProgress } from '@/generated/option_candidates_page.v2'
import { requestRefetch } from '@/shell/refetch'

export type { ScanProgress }

const POLL_MS = 5000
const marketName = (market: string) => (market === 'jp' ? '日股' : '美股')
const stateText = (e: ScanProgress) => (e.state === 'scanning' ? '扫描中' : e.missing > 0 ? `已结束，缺 ${e.missing} 只` : '已结束')

const healthText = (e: ScanProgress) => (e.health === 'ok' ? '正常' : e.health === 'check' ? '需要看一下' : '')

export function ScanProgressBars({
  entries,
  refetch = requestRefetch,
}: {
  entries: readonly ScanProgress[]
  refetch?: () => void
}) {
  const scanning = entries.some((e) => e.state === 'scanning')
  const was = useRef(false)
  useEffect(() => {
    if (was.current && !scanning) refetch()
    was.current = scanning
    if (!scanning) return undefined
    const id = setInterval(refetch, POLL_MS)
    return () => clearInterval(id)
  }, [scanning, refetch])
  if (entries.length === 0) return null
  return (
    <div className="space-y-1" data-scan-progress-list>
      {entries.map((e) => (
        <div key={e.market} className="space-y-1 text-xs" data-scan-progress={e.market}>
          <div className="num flex flex-wrap gap-2 text-muted-foreground">
            <span className="font-semibold text-foreground">{marketName(e.market)}开盘扫描</span>
            {e.time_text ? <span>{e.time_text}</span> : null}
            <span>
              {e.captured}/{e.planned}
            </span>
            <span>{e.percent}%</span>
            <span>{stateText(e)}</span>
            {e.health ? <span data-scan-health={e.health}>{healthText(e)}</span> : null}
          </div>
          <Progress value={e.percent} />
        </div>
      ))}
    </div>
  )
}
