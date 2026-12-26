// The dot of the data state at the right of the navigation bar (R-optdesk-446): the level of the completion block of
// the data health page, asked once a minute. It is grey when the answer cannot be read.
import { useEffect, useState } from 'react'
import { REFETCH_MS } from '@/shell/refetch'

type Level = 'ok' | 'warn' | 'down' | 'unknown'

const LOOK: Record<Level, { label: string; colour: string }> = {
  ok: { label: '数据正常', colour: 'bg-success' },
  warn: { label: '有数据在重试', colour: 'bg-warn-fill' },
  down: { label: '有数据要你处理', colour: 'bg-down' },
  unknown: { label: '数据状态读不到', colour: 'bg-muted-foreground' },
}

async function readLevel(): Promise<Level> {
  try {
    // eslint-disable-next-line no-restricted-globals -- R-optdesk-446: the one read of the navigation bar, the level of the data
    const response = await fetch('/data-health/level')
    if (!response.ok) return 'unknown'
    const body: unknown = await response.json()
    const level = typeof body === 'object' && body !== null && 'level' in body ? body.level : null
    return level === 'ok' || level === 'warn' || level === 'down' ? level : 'unknown'
  } catch {
    return 'unknown'
  }
}

export function StatusDot() {
  const [level, setLevel] = useState<Level>('unknown')
  useEffect(() => {
    let live = true
    const read = () => void readLevel().then((next) => live && setLevel(next))
    read()
    const id = setInterval(read, REFETCH_MS)
    return () => {
      live = false
      clearInterval(id)
    }
  }, [])
  const { label, colour } = LOOK[level]
  return (
    <a
      href="/data-health"
      data-level={level}
      aria-label={label}
      title={label}
      className="ml-auto flex size-11 shrink-0 items-center justify-center"
    >
      <span aria-hidden className={`size-2.5 rounded-full ${colour}`} />
    </a>
  )
}
