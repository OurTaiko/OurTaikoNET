import { afterEach, expect, it } from 'vitest'
import { setArea } from '../source'
import { chartKeys, chartQueries } from './charts'

afterEach(() => setArea('fanmade'))

it('keeps search counts in the requested library, including after a source switch', () => {
  setArea('fanmade')
  const query = { q: '2000', page: 1, pageSize: 1 }
  const other = chartQueries.list(query, false, 'official')
  expect(other.queryKey).not.toEqual(chartQueries.list(query).queryKey)
  expect(other.queryKey).not.toEqual(
    chartQueries.list({ ...query, level: '10' }, false, 'official').queryKey,
  )
  setArea('official')
  expect(other.queryKey).toEqual(chartKeys.list(query, false))
  expect(other.queryKey).not.toEqual(chartKeys.list(query, true))
})

it('shows the page before while the next is read, but never the songs of the other source', () => {
  const before = { items: [{ id: '1' }] } as never
  const shown = (source: 'fanmade' | 'official') => {
    const { placeholderData } = chartQueries.list({ q: 'b', page: 1 }, false, source)
    const asked = { queryKey: chartKeys.list({ q: 'a', page: 1 }, false, 'fanmade') } as never
    return typeof placeholderData === 'function' ? placeholderData(before, asked) : placeholderData
  }
  expect(shown('fanmade')).toBe(before)
  expect(shown('official')).toBeUndefined()
})
