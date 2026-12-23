import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeAll, expect, it } from 'vitest'
import type { Score, ScoreDetail, ScoreReplay } from './api/types'
import { i18n } from './i18n'
import { NotificationProvider } from './notifications'
import { scoreKeys } from './queries/scores'
import { lanes, ScorePage } from './score-page'
import { setArea } from './source'

beforeAll(() => i18n.changeLanguage('zh-Hans'))

const score = (id: string, fields: Partial<Score> = {}): Score => ({
  id,
  userId: 'u-' + id,
  songId: 'song',
  difficultyId: 17,
  course: 'Oni',
  side: 'single',
  good: 400,
  ok: 20,
  bad: 3,
  score: 903700,
  drumroll: 12,
  max_combo: 210,
  ClearStatus: 1,
  adlib: [0, 0],
  mines: 0,
  isLatest: true,
  submittedAt: '2026-12-23T12:00:00Z',
  hasReplay: true,
  twoPlayer: true,
  scoreRank: 3,
  ...fields,
})
const partner: ScoreDetail['partner'] = {
  seat: 1,
  score: score('first', { course: 'Hard', score: 712340, ClearStatus: 2 }),
  level: 7,
  player: { id: 'u-first', nickname: 'Katsu', avatarPath: '' },
}

const recording = (id: string, course: string): ScoreReplay => ({
  score: score(id, { course }),
  nickname: id,
  replay: {},
})

/** The page of the play `second`, made by Don; `recordings` have been read. */
function page(fields: Partial<ScoreDetail>, search = '', recordings: ScoreReplay[] = []) {
  setArea('fanmade')
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  const data: ScoreDetail = {
    score: score('second'),
    player: { id: 'u-second', nickname: 'Don', avatarPath: '' },
    seat: 2,
    partner,
    chart: {
      id: 'song',
      title: 'Song',
      subtitle: '',
      titleTranslations: {},
      subtitleTranslations: {},
      songCoverPath: '',
      level: 10,
    },
    options: null,
    rank: null,
    players: 0,
    personalBest: true,
    bestScoreId: 'second',
    playCount: 1,
    neighbors: [],
    ...fields,
  }
  client.setQueryData(scoreKeys.detail('second'), data)
  for (const one of recordings) client.setQueryData(scoreKeys.replay(one.score.id), one)
  const html = renderToStaticMarkup(
    h(
      QueryClientProvider,
      { client },
      h(
        MemoryRouter,
        { initialEntries: ['/scores/second' + search] },
        h(
          NotificationProvider,
          null,
          h(Routes, null, h(Route, { path: '/scores/:id', element: h(ScorePage) })),
        ),
      ),
    ),
  )
  client.clear()
  expect(html).toContain('data-testid="score-page"')
  return html
}

/** The card of the two who played, or ''. */
function together(fields: Partial<ScoreDetail>) {
  const card = /<section[^>]*data-testid="score-together".*?<\/section>/s
  return page(fields).match(card)?.[0] ?? ''
}

it('shows the two who played together, 1P first, and links to the other play', () => {
  const html = together({})
  expect(html).toContain(i18n.t('plays.together'))
  expect(html).toContain('href="/scores/first"')
  // Each with the block, the score and the crown of their own play.
  const [first, second] = html.split('</li>')
  expect(first).toContain('1P')
  expect(first).toContain('Katsu')
  expect(second).toContain('2P')
  expect(second).toContain('Don')
  expect(first).toContain(i18n.t('messages.hard'))
  expect(first).toContain('712,340')
  expect(first).toContain(`title="${i18n.t('plays.crown.fullCombo')}"`)
  expect(first).toContain('>7</span>')
  expect(second).toContain(i18n.t('messages.oni'))
  expect(second).toContain('>10</span>')
  expect(second).toContain('903,700')
  expect(second).toContain(`title="${i18n.t('plays.crown.clear')}"`)
  // The page's own play is the current one.
  expect(first).not.toContain('aria-current')
  expect(second).toContain('aria-current="page"')
})

it('keeps the seat of a player whose score has not come in, and says so', () => {
  const html = together({ partner: null })
  const [first, second] = html.split('</li>')
  expect(first).toContain('1P')
  expect(first).toContain(i18n.t('plays.partnerAbsent'))
  expect(first).not.toContain('href')
  expect(second).toContain('Don')
})

it('shows no crown for a play that did not clear', () => {
  const failed = { ...partner!, score: score('first', { ClearStatus: 0 }) }
  const [first, second] = together({ partner: failed }).split('</li>')
  expect(first).not.toContain('title="')
  expect(second).toContain(`title="${i18n.t('plays.crown.clear')}"`)
})

it("names each play's link by what it shows", () => {
  const [first] = together({}).split('</li>')
  expect(first).not.toMatch(/<a[^>]*aria-label/)
  // The initial that stands in for a picture is not part of the name.
  expect(first).toMatch(/<span[^>]*aria-hidden="true"[^>]*>K<\/span>/)
})

it('has no such card for a play by one', () => {
  expect(
    together({ seat: null, partner: null, score: score('second', { twoPlayer: false }) }),
  ).toBe('')
})

it('has no such card where the server says nothing of plays by two', () => {
  // A server rolled back to before they were linked, under this page.
  const older: Partial<Score> = score('second')
  delete older.twoPlayer
  expect(together({ seat: undefined, partner: undefined, score: older as Score })).toBe('')
  const watched = page({ seat: undefined, partner: undefined, score: older as Score }, '?play=1')
  expect(watched).not.toContain(i18n.t('plays.partnerReplayUnavailable'))
})

it('puts the two recordings on their seats, from whichever play they were opened', () => {
  const [oni, hard] = [recording('up', 'Oni'), recording('down', 'Hard')]
  expect(lanes(oni, hard, 1)).toEqual({ course: 'Oni', replay: oni, second: hard })
  expect(lanes(hard, oni, 2)).toEqual({ course: 'Oni', replay: oni, second: hard })
  // Alone, a play is on the one lane there is, whatever its seat was.
  expect(lanes(hard, null, 2)).toEqual({ course: 'Hard', replay: hard, second: null })
})

it("says when the partner's recording cannot be shown beside this one", () => {
  const unavailable = i18n.t('plays.partnerReplayUnavailable')
  const [own, theirs] = [recording('second', 'Oni'), recording('first', 'Hard')]
  const beside = (fields: Partial<Score>) => ({
    partner: { ...partner!, score: score('first', fields) },
  })
  expect(page({ partner: null }, '?play=1', [own])).toContain(unavailable)
  expect(page(beside({ hasReplay: false }), '?play=1', [own])).toContain(unavailable)
  expect(page(beside({ isLatest: false }), '?play=1', [own, theirs])).toContain(unavailable)
  // Not while it is being asked for, nor when it is there, nor unless the recording is open.
  expect(page({}, '?play=1', [own])).not.toContain(unavailable)
  expect(page({}, '?play=1', [own, theirs])).not.toContain(unavailable)
  expect(page({ partner: null })).not.toContain(unavailable)
  const alone = { seat: null, partner: null, score: score('second', { twoPlayer: false }) }
  expect(page(alone, '?play=1', [own])).not.toContain(unavailable)
})
