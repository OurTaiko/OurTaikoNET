import { expect, it } from 'vitest'
import { directQuery, normalizeSearch, relaxedQueries, textMatches } from './text'

it('reads a search the same however it is written', () => {
  expect(normalizeSearch('  ＴＥＮＫＡＩ　Kansoku ')).toBe('tenkai kansoku')
  expect(normalizeSearch('ユウゲン')).toBe('ゆうげん')
  expect(normalizeSearch('六級 達人')).toBe('六级 达人')
})

it('finds a name by every word of a search, or by the whole of it without spaces', () => {
  expect(textMatches(['2026六段'], '2026六段')).toBe(true)
  expect(textMatches(['2026 六段'], '2026六段')).toBe(true)
  expect(textMatches(['2026六段'], '2026 六段')).toBe(true)
  expect(textMatches(['幽玄ノ乱', 'Tatsh'], 'tatsh 幽玄')).toBe(true)
  expect(textMatches(['幽玄ノ乱'], '幽玄 tatsh')).toBe(false)
  expect(textMatches(['達人'], '达人')).toBe(true)
  expect(textMatches(['anything'], '  ')).toBe(true)
  expect(textMatches([null, undefined, ''], 'x')).toBe(false)
})

it('cuts a search that finds nothing into shorter ones, the longest first', () => {
  expect(relaxedQueries('2026六段')).toEqual(['2026', '六段'])
  expect(relaxedQueries('幽玄ノ乱 oni')).toEqual(['幽玄ノ乱', 'oni', '幽玄'])
  // One word of one kind has nothing shorter worth trying.
  expect(relaxedQueries('nothing')).toEqual([])
  expect(relaxedQueries('Tenkai 天体')).toEqual(['Tenkai', '天体'])
  expect(relaxedQueries('a六')).toEqual([])
})

it('knows a 段位 code and a chart number or ID when it sees one', () => {
  expect(directQuery('abc123')).toEqual({ danCode: 'ABC123' })
  expect(directQuery('#512')).toEqual({ chart: '512' })
  expect(directQuery('123456')).toEqual({ danCode: '123456', chart: '123456' })
  expect(directQuery('0123ab')).toEqual({ danCode: '0123AB' })
  expect(directQuery('0' + 'a'.repeat(31))).toEqual({ chart: '0' + 'a'.repeat(31) })
  expect(directQuery('幽玄')).toEqual({})
  expect(directQuery('#0')).toEqual({})
})
