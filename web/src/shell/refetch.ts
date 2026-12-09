import { useEffect, useState } from 'react'
import { loadPayload } from '@/vm'

// The one refetch mechanism of every open page: every 60 seconds the page document is fetched again and its embedded
// payload replaces the shown one, so the price, its time and the stale mark follow the server. A failed or unreadable
// answer keeps the payload on screen.
export const REFETCH_MS = 60_000

const fetchPageHtml = async (): Promise<string> => {
  // eslint-disable-next-line no-restricted-globals -- R-optdesk-182: the one sanctioned request, the open page reloading its own document every 60 seconds
  const response = await fetch(window.location.href, { headers: { Accept: 'text/html' } })
  if (!response.ok) throw new Error(`refetch: ${response.status}`)
  return response.text()
}

export function useRefetchedPayload(
  initial: unknown,
  fetchHtml: () => Promise<string> = fetchPageHtml,
): unknown {
  const [payload, setPayload] = useState(initial)
  useEffect(() => {
    const id = setInterval(() => {
      fetchHtml()
        .then((text) => setPayload(loadPayload(new DOMParser().parseFromString(text, 'text/html'))))
        .catch((err: unknown) => console.warn('page refetch failed, keeping the shown data', err))
    }, REFETCH_MS)
    return () => clearInterval(id)
  }, [fetchHtml])
  return payload
}
