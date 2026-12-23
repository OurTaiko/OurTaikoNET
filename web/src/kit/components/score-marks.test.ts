import { describe, expect, it } from 'vitest'
import { accuracy, scoreRankName, trend } from './score-marks'

describe('accuracy', () => {
  it('counts a 良 whole and a 可 half over every judged note', () => {
    expect(accuracy({ good: 812, ok: 71, bad: 0 })?.toFixed(2)).toBe('95.98')
    expect(accuracy({ good: 1, ok: 1, bad: 2 })).toBe(37.5)
    expect(accuracy({ good: 10, ok: 0, bad: 0 })).toBe(100)
  })
  it('is none for a play without a judged note', () => {
    expect(accuracy({ good: 0, ok: 0, bad: 0 })).toBeNull()
  })
})

describe('scoreRankName', () => {
  it('names the seven ranks and nothing else', () => {
    expect([1, 2, 3, 4, 5, 6, 7].map(scoreRankName)).toEqual([
      '白粋',
      '銅粋',
      '銀粋',
      '金雅',
      '桃雅',
      '紫雅',
      '極',
    ])
    expect([0, null, undefined, 8].map(scoreRankName)).toEqual(['', '', '', ''])
  })
})

describe('trend', () => {
  it('spreads the plays across the box, the highest at the top', () => {
    expect(trend([100, 300, 200], 100, 50, 0)).toEqual([
      [0, 50],
      [50, 0],
      [100, 25],
    ])
  })
  it('keeps equal scores on one line, and draws nothing of a single play', () => {
    expect(trend([5, 5], 10, 10, 0)).toEqual([
      [0, 10],
      [10, 10],
    ])
    expect(trend([5], 10, 10)).toEqual([])
  })
})
