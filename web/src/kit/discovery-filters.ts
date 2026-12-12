export const dimensions = ['stamina', 'handspeed', 'burst', 'rhythm', 'complex'] as const
export const ranges = ['Constant', 'Bpm'] as const
export type Dimension = (typeof dimensions)[number]
export type Range = (typeof ranges)[number]
export type DiscoveryFilters = Record<`${'min' | 'max'}${Range}` | 'focus', string>

export function validRange(range: Range, min: string, max: string): boolean {
  const valid = (value: string) => {
    if (!value) return true
    const n = Number(value)
    return range === 'Constant'
      ? /^\d+(\.\d)?$/.test(value) && n <= 15.5
      : /^\d+(\.\d{1,3})?$/.test(value) && Number.isFinite(n) && n > 0
  }
  return valid(min) && valid(max) && (!min || !max || Number(min) <= Number(max))
}

export function readDiscoveryFilters(params: URLSearchParams): DiscoveryFilters {
  const focus = dimensions.find((item) => item === params.get('focus')) ?? ''
  const filters = { minConstant: '', maxConstant: '', minBpm: '', maxBpm: '', focus }
  for (const range of ranges) {
    const min = params.get(`min${range}`) ?? ''
    const max = params.get(`max${range}`) ?? ''
    if (validRange(range, min, max)) {
      filters[`min${range}`] = min
      filters[`max${range}`] = max
    }
  }
  return filters
}

/** What the list's `focus` filter matches for a route: its highest positive dimension, ties included. */
export function strongest(values: Record<Dimension, number>): Dimension[] {
  const top = Math.max(...dimensions.map((d) => values[d]))
  return top > 0 ? dimensions.filter((d) => values[d] === top) : []
}
