import { describe, expect, it } from 'vitest'
import { pageAsked } from './pager'

describe('pageAsked', () => {
  it('takes a page there is as typed', () => {
    expect(pageAsked('7', 23)).toBe(7)
    expect(pageAsked(' 23 ', 23)).toBe(23)
  })

  it('keeps a number within the pages there are', () => {
    expect(pageAsked('0', 23)).toBe(1)
    expect(pageAsked('-4', 23)).toBe(1)
    expect(pageAsked('999', 23)).toBe(23)
    expect(pageAsked('2.9', 23)).toBe(2)
  })

  it('asks for nothing when no number was typed', () => {
    expect(pageAsked('', 23)).toBeNull()
    expect(pageAsked('  ', 23)).toBeNull()
    expect(pageAsked('abc', 23)).toBeNull()
    expect(pageAsked('Infinity', 23)).toBeNull()
  })
})
