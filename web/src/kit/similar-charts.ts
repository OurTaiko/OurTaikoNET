import type { Difficulty } from './api/types'
import { formatConstant } from './difficulty-constants'
import { strongest } from './discovery-filters'

// How far the main constant may differ, in tenths, on either side.
const reach = 3

/**
 * The chart list's filters for charts like this block: the same course, a main constant near
 * its own as it is written, and the same strongest skill. A branching block goes by its master
 * route, the one its page shows first. Undefined for a block without constants.
 */
export function similarFilters(difficulty: Difficulty | undefined) {
  const routes = difficulty?.constants ?? []
  const route = routes.find((r) => r.route === 'master') ?? routes[0]
  if (!difficulty || !route) return undefined
  const tenths = Math.round(Number(formatConstant(route.mainConstant)) * 10)
  const bound = (value: number) => formatConstant(Math.min(155, Math.max(0, value)) / 10)
  return {
    course: difficulty.course,
    minConstant: bound(tenths - reach),
    maxConstant: bound(tenths + reach),
    focus: strongest(route)[0] ?? '',
  }
}
