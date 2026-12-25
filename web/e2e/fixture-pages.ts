// Which page directory of web/src/pages each rendered fixture (web/fixtures/<dir>/ok.json) exercises, and the
// ratchet check: every page has a render fixture or is on the list of pages still without one.
export const fixturePage: Record<string, string> = {
  'base-data-page': 'base_data',
  'companies-page': 'companies',
  'company-page': 'company',
  'home-page': 'home',
  'household-page': 'household',
  'household-risk': 'risk',
  'macro-page': 'macro',
  'macro-summary': 'home',
  'positions-page': 'positions',
  'structures-list': 'structure',
  'today-page': 'today',
}

// The pages that have neither a fixture nor an entry in `pending`.
export function pagesWithoutFixture(pageDirs: string[], fixtureDirs: string[], pending: string[]): string[] {
  const known = new Set([...fixtureDirs, ...pending])
  return pageDirs.filter((p) => !known.has(p))
}
