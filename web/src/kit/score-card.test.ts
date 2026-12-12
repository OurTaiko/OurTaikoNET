import { expect, it } from 'vitest'
import type { ScoreDetail } from './api/types'
import { scoreCard } from './score-card'

const words = {
  title: '吸哈2000',
  subtitle: 'Linda AI-CUE',
  block: '魔王 ★10 · 官方',
  crown: '全连',
  labels: { good: '良', ok: '可', bad: '不可', combo: '最大连段', accuracy: '精度', rank: '排名' },
  site: 'net.ourtaiko.org',
}
const play = (over: Partial<ScoreDetail> = {}, score: object = {}) =>
  ({
    score: {
      score: 881850,
      good: 700,
      ok: 100,
      bad: 0,
      max_combo: 800,
      ClearStatus: 2,
      submittedAt: '2026-12-10T08:00:00Z',
      ...score,
    },
    player: { id: 'p', nickname: 'Don', avatarPath: '' },
    rank: 12,
    ...over,
  }) as unknown as ScoreDetail

it('says the song, who played it and how it went', () => {
  const card = scoreCard(play(), words, 'zh-CN')
  expect(card).toMatchObject({
    title: '吸哈2000',
    block: '魔王 ★10 · 官方',
    player: 'Don',
    score: '881,850',
    crown: '全连',
    crownLevel: 2,
    site: 'net.ourtaiko.org',
  })
  expect(card.facts).toEqual([
    ['良', '700'],
    ['可', '100'],
    ['不可', '0'],
    ['最大连段', '800'],
    ['精度', '93.75%'],
    ['排名', '#12'],
  ])
  expect(card.date).toContain('2026')
})

it('leaves out a rank the play does not have and an accuracy that cannot be worked out', () => {
  const card = scoreCard(play({ rank: null }, { good: 0, ok: 0, bad: 0 }), words, 'zh-CN')
  expect(card.facts.map(([label]) => label)).toEqual(['良', '可', '不可', '最大连段'])
})
