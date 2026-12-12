import { readDiscoveryFilters, type DiscoveryFilters } from './discovery-filters'
export const sharedChartOrders = ['hot', 'top', 'comments', 'updated'] as const
export const filterCourses = ['Easy', 'Normal', 'Hard', 'Oni', 'Edit'] as const
/** The chart list's filters both sites have; '' is no filter (and the newest first). */
export type ChartFilters = DiscoveryFilters & {
  order: string
  category: string
  tag: string
  /** The event (SiteEvent id) the charts were entered in. */
  event: string
  course: string
  level: string
}

/** The shared filters as the address has them, values the API would refuse dropped. */
export function readChartFilters(params: URLSearchParams, orders: readonly string[]): ChartFilters {
  const order = params.get('order') || ''
  const course = params.get('course') || ''
  const level = Number(params.get('level'))
  return {
    ...readDiscoveryFilters(params),
    order: orders.includes(order) ? order : '',
    category: params.get('category') || '',
    tag: params.get('tag') || '',
    event: params.get('event') || '',
    course: (filterCourses as readonly string[]).includes(course) ? course : '',
    level: Number.isInteger(level) && level >= 1 && level <= 10 ? String(level) : '',
  }
}

// A search carried to the other library starts on its first page. Tags are global,
// whereas events and some categories and sort orders belong to just one source.
export function sharedChartSearch(params: URLSearchParams) {
  const next = new URLSearchParams()
  if (params.get('owner')) return next
  const { course, level, category, tag, order } = readChartFilters(params, sharedChartOrders)
  const q = params.get('q')
  if (q?.trim()) next.set('q', q)
  if (course) next.set('course', course)
  if (level) next.set('level', level)
  if (category && category !== 'rhythm-game' && category !== 'namco') next.set('category', category)
  if (tag) next.set('tag', tag)
  if (order) next.set('order', order)
  for (const [name, value] of Object.entries(readDiscoveryFilters(params))) {
    if (value) next.set(name, value)
  }
  return next
}
