import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { onlineManager, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'
import { ApiError } from './api/request'
import type { ChartBase, Score, ScoreDetail, ScoreReplay } from './api/types'
import { i18n } from './i18n'
import { NotificationProvider } from './notifications'
import { chartKeys } from './queries/charts'
import { scoreKeys, scoreQueries } from './queries/scores'
import { lanes, ScorePage } from './score-page'
import { setArea } from './source'

// The chart player as the page gives it what to show; it needs a browser.
const player = vi.hoisted(() => ({ given: null as Record<string, unknown> | null }))
vi.mock('./chart-player', () => ({
  default: (props: Record<string, unknown>) => {
    player.given = props
    return null
  },
}))
vi.mock('./chart-tja', () => ({
  useChartTja: (_: unknown, file?: { sha256: string } | null) => {
    const text = file ? 'TJA of ' + file.sha256 : ''
    return { source: text, titled: text, error: '', reload: () => {} }
  },
}))

beforeAll(() => i18n.changeLanguage('zh-Hans'))
// Offline nothing is asked for: the page shows what it has been given.
beforeEach(() => onlineManager.setOnline(false))
afterEach(() => onlineManager.setOnline(true))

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
  replayPlayable: true,
  twoPlayer: true,
  remote: false,
  scoreRank: 3,
  ...fields,
})
const partner: ScoreDetail['partner'] = {
  seat: 1,
  score: score('first', { course: 'Hard', score: 712340, ClearStatus: 2 }),
  level: 7,
  player: { id: 'u-first', nickname: 'Katsu', avatarPath: '' },
}

/** The files of one version of the chart. */
const filesOf = (version: string): NonNullable<ScoreReplay['files']> => {
  const file = (kind: string) => ({
    path: `fanmade/${version}.${kind}`,
    sha256: version,
    size: 1,
    contentType: '',
  })
  return { tja: file('tja'), audio: file('ogg') }
}
const recording = (id: string, course: string, version = 'now'): ScoreReplay => ({
  score: score(id, { course, isLatest: version === 'now' }),
  nickname: id,
  replay: {},
  files: filesOf(version),
})

/**
 * The page of the play `second`, made by Don; `recordings` have been read, and reading the
 * partner's ended in `failure`.
 */
function page(
  fields: Partial<ScoreDetail>,
  search = '',
  recordings: ScoreReplay[] = [],
  failure: Error | null = null,
) {
  setArea('fanmade')
  const client = new QueryClient({
    // What failed is not asked for as the page is made, which would show it as still to come.
    defaultOptions: { queries: { gcTime: Infinity, retryOnMount: false } },
  })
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
  client.setQueryData(chartKeys.detail('song', 'id'), {
    id: 'song',
    difficulties: [],
  } as unknown as ChartBase)
  for (const one of recordings) client.setQueryData(scoreKeys.replay(one.score.id), one)
  if (failure)
    client
      .getQueryCache()
      .build(client, { queryKey: scoreKeys.replay('first') })
      .setState({ status: 'error', error: failure })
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

/** What the page of that play, its recording open, gives the player; null while it has no player. */
async function watched(
  fields: Partial<ScoreDetail>,
  recordings: ScoreReplay[],
  failure: Error | null = null,
) {
  // The player's code comes after the page: it is there the second time.
  page(fields, '?play=1', recordings, failure)
  await vi.dynamicImportSettled()
  player.given = null
  page(fields, '?play=1', recordings, failure)
  return player.given as Record<string, unknown> | null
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

it('says on the card whether the two played on one machine or on two', () => {
  const kind = (fields: Partial<ScoreDetail>) =>
    together(fields).match(/<h2.*?<\/svg>([^<]*)<.*?<\/svg>([^<]*)<.*?<\/h2>/s)?.[2]
  const remote = score('second', { remote: true })
  expect(kind({})).toBe(i18n.t('plays.twoPlayer'))
  expect(kind({ score: remote })).toBe(i18n.t('plays.remoteTwoPlayer'))
  // One score is enough to know.
  expect(kind({ score: remote, partner: null })).toBe(i18n.t('plays.remoteTwoPlayer'))
})

it('has no such card for a play by one', () => {
  expect(
    together({ seat: null, partner: null, score: score('second', { twoPlayer: false }) }),
  ).toBe('')
})

it('has no such card where the server says nothing of plays by two', async () => {
  // A server rolled back to before they were linked, under this page.
  const older: Partial<Score> = score('second')
  delete older.twoPlayer
  expect(together({ seat: undefined, partner: undefined, score: older as Score })).toBe('')
  const given = await watched({ seat: undefined, partner: undefined, score: older as Score }, [
    recording('second', 'Oni'),
  ])
  expect(given).toMatchObject({ seat: 1, second: null, note: undefined })
})

it('puts the two recordings on their seats, from whichever play they were opened', () => {
  const [oni, hard] = [recording('up', 'Oni'), recording('down', 'Hard')]
  expect(lanes(oni, hard, 1)).toEqual({ course: 'Oni', replay: oni, second: hard })
  expect(lanes(hard, oni, 2)).toEqual({ course: 'Oni', replay: oni, second: hard })
  // Alone, a play is on the one lane there is, whatever its seat was.
  expect(lanes(hard, null, 2)).toEqual({ course: 'Hard', replay: hard, second: null })
})

const [own, theirs] = [recording('second', 'Oni'), recording('first', 'Hard')]

it("plays the two recordings together, the hands this play's", async () => {
  expect(await watched({}, [own, theirs])).toMatchObject({
    course: 'Hard',
    replay: theirs,
    second: own,
    seat: 2,
    note: undefined,
  })
})

it('plays the two recordings of a remote play together as well', async () => {
  const remote = {
    score: score('second', { remote: true }),
    partner: { ...partner!, score: score('first', { remote: true }) },
  }
  const shown = { replay: theirs, second: own, seat: 2, note: undefined }
  expect(await watched(remote, [own, theirs])).toMatchObject(shown)
})

it("plays this one alone, and says why, where the partner's recording cannot be shown", async () => {
  const beside = (fields: Partial<Score>) => ({
    partner: { ...partner!, score: score('first', fields) },
  })
  const why = (reason: 'absent' | 'noReplay' | 'outdated' | 'unread') => ({
    ...{ course: 'Oni', replay: own, second: null },
    note: i18n.t(`plays.partnerReplay.${reason}`),
  })
  expect(await watched({ partner: null }, [own])).toMatchObject(why('absent'))
  expect(await watched(beside({ hasReplay: false }), [own])).toMatchObject(why('noReplay'))
  // The other play was retired: its files are gone, or are not this one's.
  const old = { isLatest: false, replayPlayable: false }
  expect(await watched(beside(old), [own, theirs])).toMatchObject(why('outdated'))
  expect(
    await watched(beside({ isLatest: false }), [own, recording('first', 'Hard', 'v1')]),
  ).toMatchObject(why('outdated'))
  expect(await watched({}, [own], new ApiError('down', 0, 503))).toMatchObject(why('unread'))
  // Deleted since the page was read.
  expect(await watched({}, [own], new ApiError('gone', 0, 404))).toMatchObject(why('absent'))
  // A play by one has nobody missing.
  const single = { seat: null, partner: null, score: score('second', { twoPlayer: false }) }
  expect(await watched(single, [own])).toMatchObject({ ...why('absent'), note: undefined })
})

it('waits for the recording of the partner, and to know who that is now', async () => {
  expect(await watched({}, [own])).toBeNull()
  // Shown from an earlier visit while it is read again: the partner's play may have come or gone.
  onlineManager.setOnline(true)
  expect(await watched({ partner: null }, [own])).toBeNull()
})

it("reads a recording once, whether it is the play's own or the partner's", () => {
  expect(scoreQueries.partnerReplay('first').queryKey).toEqual(
    scoreQueries.replay('first').queryKey,
  )
})

it('plays a recording over the files it was played on, whether or not they were replaced', async () => {
  expect(await watched({}, [own, theirs])).toMatchObject({ source: 'TJA of now' })
  const [mine, others] = [recording('second', 'Oni', 'v1'), recording('first', 'Hard', 'v1')]
  const old = { score: mine.score, partner: { ...partner!, score: others.score } }
  // The two of a play retired together are still shown together.
  expect(await watched(old, [mine, others])).toMatchObject({
    source: 'TJA of v1',
    replay: others,
    second: mine,
    note: undefined,
  })
  // So are they when only the partner's was retired: this one keeps the files it was made on.
  const partly = { partner: { ...partner!, score: others.score } }
  expect(await watched(partly, [{ ...own, files: filesOf('v1') }, others])).toMatchObject({
    source: 'TJA of v1',
    replay: others,
    note: undefined,
  })
})

it('says what a play of replaced files can still show', async () => {
  const single = { seat: null, partner: null }
  const old = (fields: Partial<Score>) =>
    page({ ...single, score: score('second', { twoPlayer: false, isLatest: false, ...fields }) })
  const [plays, gone] = [i18n.t('plays.oldVersionReplay'), i18n.t('plays.oldVersionReplayGone')]
  const kept = old({})
  expect(kept).toContain('data-testid="watch-replay"')
  expect(kept).toContain(plays)
  const lost = old({ replayPlayable: false })
  expect(lost).not.toContain('data-testid="watch-replay"')
  expect(lost).toContain(gone)
  const bare = old({ hasReplay: false, replayPlayable: false })
  expect(bare).toContain(i18n.t('plays.oldVersionText'))
  expect(bare).not.toContain(plays)
  expect(bare).not.toContain(gone)
})
