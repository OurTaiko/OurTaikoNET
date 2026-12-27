import { describe, expect, it } from 'vitest'
import { addressNow, areaOf } from './source'

describe('areaOf', () => {
  it('tells the song sources from the pages of no source', () => {
    expect(areaOf('/fanmade/charts/1')).toBe('fanmade')
    expect(areaOf('/official/')).toBe('official')
    expect(areaOf('/players/1')).toBe('')
    expect(areaOf('/charts/1')).toBeNull()
  })
})

describe('addressNow', () => {
  it.each([
    ['/fanmade/dans', '/dans'],
    ['/official/dans/new', '/dans/new'],
    ['/fanmade/dans/abc/edit', '/dans/abc/edit'],
    ['/official/dans/abc/comments/7', '/dans/abc/comments/7'],
  ])("turns %s, from when the 段位 courses were a source's, to %s", (from, to) => {
    expect(addressNow(from)).toBe(to)
    expect(areaOf(to)).toBe('')
  })
  it.each(['/dans/abc', '/fanmade/charts/abc', '/fanmade/dansu', '/'])('leaves %s', (path) => {
    expect(addressNow(path)).toBe(path)
  })
})
