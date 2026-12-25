import { useEffect, useState } from 'react'
import { loadPayload } from '@/vm'

// The one refetch mechanism of every open page: every 60 seconds the page document is fetched again and its embedded
// payload replaces the shown one, so the price, its time and the stale mark follow the server. A failed or unreadable
// answer keeps the payload on screen.
export const REFETCH_MS = 60_000

// R-optdesk-185: a page that wants its data now (a re-capture was posted, is running or ended) asks with this event.
export const REFETCH_EVENT = 'optdesk:refetch'
export const requestRefetch = (): void => {
  window.dispatchEvent(new Event(REFETCH_EVENT))
}

// R-optdesk-400: html is null when the server answers 304, that the page named by the sent ETag still stands.
export type PageAnswer = { html: string | null; etag: string | null }

const fetchPageHtml = async (etag: string | null): Promise<PageAnswer> => {
  const headers: Record<string, string> = { Accept: 'text/html' }
  if (etag !== null) headers['If-None-Match'] = etag
  // eslint-disable-next-line no-restricted-globals -- R-optdesk-182: the one sanctioned request, the open page reloading its own document every 60 seconds
  const response = await fetch(window.location.href, { headers })
  if (response.status === 304) return { html: null, etag }
  if (!response.ok) throw new Error(`refetch: ${response.status}`)
  return { html: await response.text(), etag: response.headers.get('ETag') }
}

export function useRefetchedPayload(
  initial: unknown,
  // A fetcher may answer the page text alone: a page with no ETag.
  fetchHtml: (etag: string | null) => Promise<PageAnswer | string> = fetchPageHtml,
): unknown {
  const [payload, setPayload] = useState(initial)
  useEffect(() => {
    let inFlight = false
    let lastAt = Date.now()
    let shownEtag: string | null = null // the ETag of the shown payload; the page's first document has none here
    const refetch = () => {
      inFlight = true
      lastAt = Date.now()
      fetchHtml(shownEtag)
        .then((answer) => {
          const { html, etag } = typeof answer === 'string' ? { html: answer, etag: null } : answer
          if (html === null) return
          setPayload(loadPayload(new DOMParser().parseFromString(html, 'text/html')))
          shownEtag = etag
        })
        .catch((err: unknown) => console.warn('page refetch failed, keeping the shown data', err))
        .finally(() => {
          inFlight = false
        })
    }
    // The timer and the return to a visible page skip a hidden page and a request still running; the event does not.
    const timed = () => {
      if (document.visibilityState === 'hidden' || inFlight) return
      refetch()
    }
    const onVisible = () => {
      if (document.visibilityState !== 'visible' || Date.now() - lastAt < REFETCH_MS) return
      timed()
    }
    const id = setInterval(timed, REFETCH_MS)
    window.addEventListener(REFETCH_EVENT, refetch)
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      clearInterval(id)
      window.removeEventListener(REFETCH_EVENT, refetch)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [fetchHtml])
  return payload
}
