// The post of a manual re-capture (R-optdesk-185): the owner cookie of the page authorises it, the server enqueues the
// request of R-optdesk-184 and answers at once; the progress comes back in the page data.
export async function postRecapture(market: string, symbol: string): Promise<void> {
  const body = new URLSearchParams({ market, symbol })
  // eslint-disable-next-line no-restricted-globals -- R-optdesk-185: the one sanctioned write of the candidates page, the re-capture button
  const response = await fetch('/owner-recapture', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body,
  })
  if (!response.ok) throw new Error(`recapture: ${response.status}`)
}
