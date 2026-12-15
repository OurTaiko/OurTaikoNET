import { expect, it } from 'vitest'
import type { ChartBase, Dan } from '../api/types'
import { directAddress, searchAddress } from './site-search'

it('sends a search to the page of the whole site, the text as typed', () => {
  expect(searchAddress('  吸哈2000 & A+B #1 ')).toBe(
    '/search?' + new URLSearchParams({ q: '吸哈2000 & A+B #1' }),
  )
  expect(searchAddress('   ')).toBe('/search')
})

it('leads a search that names one thing straight to it', () => {
  expect(
    directAddress({ kind: 'chart', source: 'fanmade', chart: { id: 'abc' } as ChartBase }),
  ).toBe('/fanmade/charts/abc')
  expect(directAddress({ kind: 'dan', source: 'official', dan: { id: 'd 1' } as Dan })).toBe(
    '/official/dans/d%201',
  )
})
