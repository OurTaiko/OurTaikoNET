import { beforeEach, expect, it, vi } from 'vitest'
import { clearSearchHistory, readSearchHistory, rememberSearch } from './search-history'

beforeEach(() => {
  const kept = new Map<string, string>()
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => kept.get(key) ?? null,
    setItem: (key: string, value: string) => void kept.set(key, value),
    removeItem: (key: string) => void kept.delete(key),
  })
})

it('keeps the newest eight searches, each once whatever its case', () => {
  for (let n = 1; n <= 9; n++) rememberSearch(`song ${n}`)
  expect(readSearchHistory()).toEqual([9, 8, 7, 6, 5, 4, 3, 2].map((n) => `song ${n}`))
  expect(rememberSearch('  SONG 5 ')).toEqual([
    'SONG 5',
    ...[9, 8, 7, 6, 4, 3, 2].map((n) => `song ${n}`),
  ])
  expect(rememberSearch('   ')).toHaveLength(8)
  clearSearchHistory()
  expect(readSearchHistory()).toEqual([])
})

it('remembers nothing when the browser keeps nothing or what it kept is not a list', () => {
  localStorage.setItem('ourtaiko.search.history', '{"not":"a list"}')
  expect(readSearchHistory()).toEqual([])
  vi.stubGlobal('localStorage', {
    getItem: () => {
      throw new Error('blocked')
    },
    setItem: () => {
      throw new Error('blocked')
    },
  })
  expect(rememberSearch('song')).toEqual(['song'])
  expect(readSearchHistory()).toEqual([])
})
