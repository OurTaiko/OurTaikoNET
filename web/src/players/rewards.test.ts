import { describe, expect, it } from 'vitest'
import type { ListedTitle, RewardStanding } from '@players/api/types'
import type { Catalog } from '@players/don-catalog'
import {
  filterRewards,
  pastedPlayers,
  rewardKey,
  rewardLibrary,
  rewardOfKey,
  rewardPages,
  rewardRange,
} from './rewards'

const title = (id: string, visibility: 'public' | 'private') =>
  ({ id, name: id.toUpperCase(), nameTranslations: {}, visibility }) as unknown as ListedTitle

const file = { path: 'p', size: 1, sha256: 'x' }
const catalog = {
  items: {
    cos: [
      { id: 0, name: {}, file },
      { id: 30, name: { ja: '鏡もち' }, file },
    ],
    head: [],
    body: [],
    puchi: [{ id: 10000, name: { zh: '维什戴尔' }, file, icon: { ...file, path: 'icon' } }],
    paint: [{ id: 2, name: {}, file }],
    background: [{ id: 1, name: { zh: '猫鼓旗舰店' }, file, icon: file }],
  },
} as unknown as Catalog

const standings: RewardStanding[] = [
  { kind: 'title', titleId: 'event', holders: 3, rules: 1, locked: false },
  { kind: 'don_item', part: 'puchi', id: 10000, holders: 122, rules: 0, locked: true },
  { kind: 'don_item', part: 'background', id: 1, holders: 0, rules: 0, locked: true },
]

describe('reward keys', () => {
  it('name an item as the backend does, and are read back', () => {
    for (const key of ['title:event', 'title:a:b', 'don:puchi:10000', 'don:background:1']) {
      const ref = rewardOfKey(key)
      expect(ref && rewardKey(ref)).toBe(key)
    }
  })
  it('name nothing when they are not an item', () => {
    for (const key of ['', 'title:', 'don:hat:1', 'don:cos:0', 'don:cos:x', 'don:cos:1:2', 'cos:1'])
      expect(rewardOfKey(key)).toBeNull()
  })
})

describe('the library', () => {
  const all = rewardLibrary(
    [title('event', 'public'), title('mine', 'private')],
    catalog,
    standings,
    'zh-Hans',
  )
  it('is the public titles and every numbered part, each with how it stands', () => {
    expect(all.map((item) => item.key)).toEqual([
      'title:event',
      'don:cos:30',
      'don:puchi:10000',
      'don:paint:2',
      'don:background:1',
    ])
    const puchi = all.find((item) => item.key === 'don:puchi:10000')
    expect(puchi).toMatchObject({ name: '维什戴尔', locked: true, holders: 122, kind: 'puchi' })
    expect(puchi?.picture?.path).toBe('icon')
    // A part nothing is kept of is anyone's; a makeup sheet is its own picture, a costume has none.
    expect(all.find((item) => item.key === 'don:cos:30')).toMatchObject({
      locked: false,
      holders: 0,
      picture: undefined,
    })
    expect(all.find((item) => item.key === 'don:paint:2')?.picture).toBe(file)
  })
  it('is narrowed by kind, standing and words', () => {
    const keys = (filter: Partial<Parameters<typeof filterRewards>[1]>) =>
      filterRewards(all, { kind: 'all', state: 'all', text: '', ...filter }).map((item) => item.key)
    expect(keys({ kind: 'title' })).toEqual(['title:event'])
    // What must be held to be used: every title, and the locked parts.
    expect(keys({ state: 'held' })).toEqual(['title:event', 'don:puchi:10000', 'don:background:1'])
    expect(keys({ state: 'ruled' })).toEqual(['title:event'])
    expect(keys({ state: 'open' })).toEqual(['don:cos:30', 'don:paint:2'])
    // Must be held, nobody holds it, no rule gives it: no player can come by it.
    expect(keys({ state: 'stuck' })).toEqual(['don:background:1'])
    expect(keys({ text: '猫鼓' })).toEqual(['don:background:1'])
    expect(keys({ text: '10000' })).toEqual(['don:puchi:10000'])
    expect(keys({ text: ' EVENT ' })).toEqual(['title:event'])
  })
})

describe('a range of the library', () => {
  const all = rewardLibrary([title('event', 'public')], catalog, standings, 'zh-Hans')
  const keys = (from: string, to: string) => rewardRange(all, from, to).map((item) => item.key)
  it('is everything between two items, whichever comes first', () => {
    expect(keys('don:cos:30', 'don:paint:2')).toEqual([
      'don:cos:30',
      'don:puchi:10000',
      'don:paint:2',
    ])
    expect(keys('don:paint:2', 'don:cos:30')).toEqual(keys('don:cos:30', 'don:paint:2'))
  })
  it('is the one item when the other is not listed', () => {
    expect(keys('title:gone', 'don:cos:30')).toEqual(['don:cos:30'])
    expect(keys('don:cos:30', 'title:gone')).toEqual([])
  })
})

describe('pasted player IDs', () => {
  it('are every run of 32 hex digits, once each', () => {
    const a = 'a'.repeat(32)
    const b = '0123456789abcdef0123456789ABCDEF'
    expect(pastedPlayers(`${a}, ${b}\n${a} someone ${'c'.repeat(33)}`)).toEqual([
      a,
      b.toLowerCase(),
    ])
    expect(pastedPlayers('nobody')).toEqual([])
  })
})

describe('the pages', () => {
  it('carry the items in their address', () => {
    expect(rewardPages.grant(['title:a b', 'don:cos:1'])).toBe(
      '/manage/rewards/grant?items=title%3Aa%20b,don%3Acos%3A1',
    )
    expect(rewardPages.rule('don:cos:1', 7)).toBe('/manage/rewards/rule?item=don%3Acos%3A1&rule=7')
  })
})
