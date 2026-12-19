// The generated type of a vm point is `never[]` (json2ts drops the schema's prefixItems); the schema fixes it as
// [day, number]. This is the one place that says so.
export type Pt = readonly [day: string, value: number]

export function pts(points: readonly unknown[]): readonly Pt[] {
  return points as readonly Pt[]
}
