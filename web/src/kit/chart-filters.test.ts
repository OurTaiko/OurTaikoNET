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
  it("carries length, note count, publishing time and the player's progress too", () => {
    const input = new URLSearchParams(
      'minDuration=60&maxDuration=120&minNotes=500&maxNotes=900&recent=week&played=unfc&following=yes',
    )
    expect(Object.fromEntries(sharedChartSearch(input))).toEqual(Object.fromEntries(input))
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
    'minDuration=0',
    'maxDuration=1.5',
    'minNotes=900&maxNotes=500',
    'maxNotes=123456',
    'recent=day',
    'played=all',
    'following=no',
  ])('ignores invalid bounds or dimensions in %s', (raw) => {
    const params = new URLSearchParams(raw + '&course=Oni')
    expect(sharedChartSearch(params).toString()).toBe('course=Oni')
  })
})
