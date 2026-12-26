// The post of a retry of the data health page (R-optdesk-446): the owner cookie authorises it and the job console
// queues the request. Its answer is a redirect, which is not followed: the page stays and asks for its data again.

// What the job console says in the first paragraph of its refusal page, or the status when it says nothing.
async function refusal(response: Response): Promise<string> {
  if (response.status === 403) return '没有登录口令：请先打开 /owner-login 登录'
  const page = new DOMParser().parseFromString(await response.text(), 'text/html')
  return page.querySelector('p')?.textContent || `提交失败（HTTP ${response.status}）`
}

// Rejects with an Error whose message is the reason to show.
export async function postRetry(path: string, fields: Record<string, string>): Promise<void> {
  let response: Response
  try {
    // eslint-disable-next-line no-restricted-globals -- R-optdesk-446: the one sanctioned write of the data health page, the retry buttons
    response = await fetch(path, {
      method: 'POST',
      credentials: 'same-origin',
      redirect: 'manual',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams(fields),
    })
  } catch {
    throw new Error('提交失败：连不上服务')
  }
  if (response.type !== 'opaqueredirect' && !response.ok) throw new Error(await refusal(response))
}
