import { expect, it } from 'vitest'
import { searchAddress } from './site-search'

it('sends a search to the page of the whole site, the text as typed', () => {
  expect(searchAddress('  吸哈2000 & A+B #1 ')).toBe(
    '/search?' + new URLSearchParams({ q: '吸哈2000 & A+B #1' }),
  )
  expect(searchAddress('   ')).toBe('/search')
})
