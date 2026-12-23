import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { areaOf } from './source'

describe('areaOf', () => {
  it('tells the song sources from the pages of no source', () => {
    expect(areaOf('/fanmade/charts/1')).toBe('fanmade')
    expect(areaOf('/official/')).toBe('official')
    expect(areaOf('/players/1')).toBe('')
    // (No menu leads to this one yet.)
    expect(areaOf('/player-models')).toBe('')
    expect(areaOf('/charts/1')).toBeNull()
  })
  // An address it does not know is taken for an old one of a source, and turned to there.
  it('knows every page the menu leads to', () => {
    const menu = readFileSync(new URL('./shell/shell.tsx', import.meta.url), 'utf8')
    const pages = [...menu.matchAll(/href: '(\/[^']*)'/g)].map((found) => found[1])
    expect(pages).toContain('/titles')
    expect(pages.filter((page) => areaOf(page) === null)).toEqual([])
  })
})
