import { describe, expect, it } from 'vitest'
import { endpoints } from './endpoints'

describe('API addresses', () => {
  it('encodes IDs as path segments for chart, cover and current song resources', () => {
    const id = '曲目/a?b#c'
    const path = `/api/v2/sources/fanmade/charts/${encodeURIComponent(id)}`
    expect(endpoints.chart(id)).toBe(path)
    expect(endpoints.chartFiles(id)).toBe(`${path}/files`)
    expect(endpoints.cover(id)).toBe(`${path}/cover`)
    expect(endpoints.resource({ id }, 'tja')).toBe(`${path}/tja`)
    expect(endpoints.resources(id)).toBe(`${path}/resources`)
  })

  it('preserves nested return URLs and search text without injecting query parameters', () => {
    const returnTo = '/charts/曲目?q=a&next=/me/charts#preview'
    const login = new URL(endpoints.login(returnTo), 'http://127.0.0.1:5173')
    // Signing in is the whole site's; it comes back to this source's page.
    expect(login.pathname).toBe('/api/v2/auth/sso/login')
    expect([...login.searchParams]).toEqual([['returnTo', '/fanmade' + returnTo]])
    for (const mine of [false, true]) {
      const list = new URL(
        endpoints.chartList({ q: 'A&B + 太鼓', order: 'hot', page: 2 }, mine),
        login.origin,
      )
      expect(list.pathname).toBe(`/api/v2/sources/fanmade/${mine ? 'me/charts' : 'charts'}`)
      expect(Object.fromEntries(list.searchParams)).toEqual({
        q: 'A&B + 太鼓',
        order: 'hot',
        page: '2',
      })
    }
    const leaderboard = new URL(
      endpoints.leaderboard('song', { difficultyId: 42, page: 3 }),
      login.origin,
    )
    expect(Object.fromEntries(leaderboard.searchParams)).toEqual({
      difficultyId: '42',
      page: '3',
    })
  })

  it('leaves empty and absent chart list filters out', () => {
    expect(endpoints.chartList({ q: '', page: 1, order: undefined, level: '' })).toBe(
      '/api/v2/sources/fanmade/charts?page=1',
    )
  })

  it('asks for the number of charts in a page when told to', () => {
    expect(endpoints.chartList({ q: '', page: 2, pageSize: 24 })).toBe(
      '/api/v2/sources/fanmade/charts?page=2&pageSize=24',
    )
  })
})

it('can count matches on the other source without changing the active source', () => {
  const query = { q: '吸哈2000', page: 1, pageSize: 1 }
  const address = endpoints.chartList(query, false, 'official')
  expect(address).toBe('/api/v2/sources/official/charts?q=%E5%90%B8%E5%93%882000&page=1&pageSize=1')
  expect(endpoints.chartList(query)).toMatch(/^\/api\/v2\/sources\/fanmade\/charts\?/)
})
