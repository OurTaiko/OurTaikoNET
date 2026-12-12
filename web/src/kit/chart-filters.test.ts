import { describe, it, expect } from 'vitest'
import { readChartFilters, sharedChartSearch } from './chart-filters'

describe('discovery filters', () => {
  it('preserves rating and tempo ranges including zero across sources', () => {
    const input = new URLSearchParams(
      'minConstant=0&maxConstant=15.5&minBpm=134.895&maxBpm=180&focus=rhythm',
    )
    expect(Object.fromEntries(sharedChartSearch(input))).toEqual(Object.fromEntries(input))
    expect(readChartFilters(input, [])).toMatchObject(Object.fromEntries(input))
  })
  it.each([
    'minConstant=11&maxConstant=10',
    'maxConstant=15.6',
    'minConstant=-1',
    'minConstant=9.34',
    'maxBpm=NaN',
    'minBpm=0',
    'minBpm=200&maxBpm=199',
    'maxBpm=1.2222',
    'focus=unknown',
  ])('ignores invalid bounds or dimensions in %s', (raw) => {
    const params = new URLSearchParams(raw + '&course=Oni')
    expect(sharedChartSearch(params).toString()).toBe('course=Oni')
  })
})
