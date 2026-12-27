import { expect, it } from 'vitest'
import type { Dan, SiteEvent } from '../api/types'
import { danMatches, eventMatches, titleAddress, titleMatches } from './catalogs'

const dan = {
  title: { ja: '六段', zh: '2026六段' },
  owner: '谱师甲',
  code: 'ABC123',
  rewards: { dan: 10 },
  songs: [
    { title: '幽玄ノ乱', subtitle: 'TAG', titleTranslations: { zh: '幽玄之乱' }, hidden: false },
    { title: '秘密の曲', subtitle: '', hidden: true },
  ],
  packs: [{ id: 'p', title: { zh: '段位道场 2026', ja: '段位道場 2026' }, formal: true }],
} as unknown as Dan

it('finds a 段位 course by its name, maker, code, rank, songs and packs', () => {
  for (const query of ['2026六段', '谱师甲', 'abc123', '六段', '幽玄之乱', 'tag', '段位道场'])
    expect(danMatches(dan, query, false)).toBe(true)
  expect(danMatches(dan, '五段', false)).toBe(false)
  // A hidden song finds its course only for whoever may see it.
  expect(danMatches(dan, '秘密', false)).toBe(false)
  expect(danMatches(dan, '秘密', true)).toBe(true)
})

it('finds a title and an event by what they are called and say', () => {
  const title = {
    id: 't',
    name: 'Don Master',
    nameTranslations: { zh: '咚大师' },
    description: '',
    obtain: '通过十段',
    ownerName: '',
  }
  expect(titleMatches(title, '咚大师')).toBe(true)
  expect(titleMatches(title, '十段')).toBe(true)
  expect(titleMatches(title, 'master don')).toBe(true)
  expect(titleAddress(title)).toBe('/titles?q=Don+Master')
  const event = { id: 'summer-2026', name: '夏祭', description: '自制谱面大赛' } as SiteEvent
  expect(eventMatches(event, '夏祭')).toBe(true)
  expect(eventMatches(event, 'summer')).toBe(true)
  expect(eventMatches(event, '大赛')).toBe(true)
  expect(eventMatches(event, '冬')).toBe(false)
})
