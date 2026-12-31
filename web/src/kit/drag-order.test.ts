import { describe, expect, it } from 'vitest'
import { dropIndex, moved, scrollSpeed } from './drag-order'

describe('moved', () => {
  it('puts an item at its new place and keeps the others in order', () => {
    const items = ['a', 'b', 'c', 'd']
    expect(moved(items, 3, 0)).toEqual(['d', 'a', 'b', 'c'])
    expect(moved(items, 0, 3)).toEqual(['b', 'c', 'd', 'a'])
    expect(moved(items, 1, 2)).toEqual(['a', 'c', 'b', 'd'])
    expect(items).toEqual(['a', 'b', 'c', 'd'])
  })
})

describe('dropIndex', () => {
  const rows = [0, 50, 100, 150].map((top) => ({ top, height: 50 }))
  it('passes a row once half of it is covered', () => {
    expect(dropIndex(rows, 1, 0)).toBe(1)
    expect(dropIndex(rows, 1, 25)).toBe(1)
    expect(dropIndex(rows, 1, 26)).toBe(2)
    expect(dropIndex(rows, 1, 80)).toBe(3)
    expect(dropIndex(rows, 1, -25)).toBe(1)
    expect(dropIndex(rows, 1, -26)).toBe(0)
  })
  it('stays within the list', () => {
    expect(dropIndex(rows, 0, -500)).toBe(0)
    expect(dropIndex(rows, 3, 500)).toBe(3)
    expect(dropIndex(rows, 3, -500)).toBe(0)
    expect(dropIndex(rows, 0, 500)).toBe(3)
  })
  it('goes by each row’s own height', () => {
    const uneven = [
      { top: 0, height: 40 },
      { top: 40, height: 100 },
      { top: 140, height: 40 },
    ]
    expect(dropIndex(uneven, 0, 50)).toBe(0)
    expect(dropIndex(uneven, 0, 51)).toBe(1)
  })
})

describe('scrollSpeed', () => {
  it('scrolls only near an edge, faster the nearer', () => {
    expect(scrollSpeed(400, 100, 800)).toBe(0)
    expect(scrollSpeed(140, 100, 800)).toBeLessThan(0)
    expect(scrollSpeed(110, 100, 800)).toBeLessThan(scrollSpeed(140, 100, 800))
    expect(scrollSpeed(780, 100, 800)).toBeGreaterThan(0)
    expect(scrollSpeed(5000, 100, 800)).toBe(scrollSpeed(800, 100, 800))
  })
})
