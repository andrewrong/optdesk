// Readable patches over a base fixture (ok.json). A test derives its stale / gap / bad-version case from
// the one base fixture instead of reading a near-copy of it. Every helper returns a new deep copy.
type Json = null | boolean | number | string | Json[] | { [key: string]: Json }
// eslint-disable-next-line @typescript-eslint/no-explicit-any -- patch helpers walk arbitrary fixture JSON
type Tree = { [key: string]: any }

export const clone = <T>(value: T): T => structuredClone(value)

function parent(root: Tree, path: string): [Tree, string] {
  const keys = path.split('/').filter((key) => key !== '')
  const last = keys.pop()
  if (last === undefined) throw new Error('empty fixture path')
  let node: Tree = root
  for (const key of keys) {
    node = node[key]
    if (node === undefined || node === null) throw new Error(`fixture path not found: ${path}`)
  }
  return [node, last]
}

/** Replaces (or adds) the value at a slash path such as `views/0/trades/gap`. */
export function withValue<T extends Tree>(base: T, path: string, value: unknown): T {
  const out = clone(base)
  const [node, key] = parent(out, path)
  node[key] = clone(value)
  return out
}

/** Deletes the keys at the slash paths; a path that does not exist is an error, so a stale patch fails loudly. */
export function withoutKeys<T extends Tree>(base: T, ...paths: string[]): T {
  const out = clone(base)
  for (const path of paths) {
    const [node, key] = parent(out, path)
    if (!(key in node)) throw new Error(`fixture path not found: ${path}`)
    delete node[key]
  }
  return out
}

/** Applies several replacements at once: `withValues(base, { 'a/b': 1, 'c': 2 })`. */
export function withValues<T extends Tree>(base: T, values: Record<string, unknown>): T {
  let out = clone(base)
  for (const [path, value] of Object.entries(values)) out = withValue(out, path, value)
  return out
}

/** The stale case: a new `stale.text`, and optionally a new `generated_at`. */
export function withStale<T extends Tree>(base: T, text: string, generatedAt?: string): T {
  const out = withValue(base, 'stale/text', text)
  if (generatedAt !== undefined) (out as Tree).generated_at = generatedAt
  return out
}

/** The gap case: the top-level `gaps` list and, optionally, `run_status`. */
export function withGap<T extends Tree>(base: T, gaps: Json[], runStatus?: string): T {
  const out = withValue(base, 'gaps', gaps)
  if (runStatus !== undefined) (out as Tree).run_status = runStatus
  return out
}

/** The bad-version case: the payload with another `schema_version`. */
export function withVersion<T extends Tree>(base: T, version: number): T {
  return withValue(base, 'schema_version', version)
}
