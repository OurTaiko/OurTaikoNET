export const dimensions = ['stamina', 'handspeed', 'burst', 'rhythm', 'complex'] as const
export type Dimension = (typeof dimensions)[number]
export const ranges = ['Constant', 'Bpm', 'Duration', 'Notes'] as const
export type Range = (typeof ranges)[number]
/** How lately a chart was published. */
export const recents = ['week', 'month', 'year'] as const
/** What the signed-in player has yet to do on a block: play it, clear it, full combo, all good. */
export const playedStates = ['unplayed', 'uncleared', 'unfc', 'unag'] as const
export type DiscoveryFilters = Record<
  `${'min' | 'max'}${Range}` | 'focus' | 'recent' | 'played' | 'following' | 'newcomer',
  string
>

export const noDiscoveryFilters: DiscoveryFilters = {
  minConstant: '',
  maxConstant: '',
  minBpm: '',
  maxBpm: '',
  minDuration: '',
  maxDuration: '',
  minNotes: '',
  maxNotes: '',
  focus: '',
  recent: '',
  played: '',
  following: '',
  newcomer: '',
}

// What the chart list API accepts: a main constant of 0–15.5 with one decimal place, a positive
// BPM with up to three, and whole seconds and notes above zero.
const formats: Record<Range, (value: string) => boolean> = {
  Constant: (value) => /^\d+(\.\d)?$/.test(value) && Number(value) <= 15.5,
  Bpm: (value) => /^\d+(\.\d{1,3})?$/.test(value) && Number(value) > 0,
  Duration: (value) => /^\d{1,5}$/.test(value) && Number(value) > 0,
  Notes: (value) => /^\d{1,5}$/.test(value) && Number(value) > 0,
}

export function validRange(range: Range, min: string, max: string): boolean {
  const valid = (value: string) => !value || formats[range](value)
  return valid(min) && valid(max) && (!min || !max || Number(min) <= Number(max))
}

export function readDiscoveryFilters(params: URLSearchParams): DiscoveryFilters {
  const one = <T extends string>(name: string, known: readonly T[]) =>
    known.find((item) => item === params.get(name)) ?? ''
  const filters = {
    ...noDiscoveryFilters,
    focus: one('focus', dimensions),
    recent: one('recent', recents),
    played: one('played', playedStates),
    // Only the charts of the players the signed-in player follows.
    following: one('following', ['yes'] as const),
    // Only the charts of makers with a few charts published so far.
    newcomer: one('newcomer', ['yes'] as const),
  }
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
