import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { setAreaCatalogues } from '@sitekit/i18n'
import { catalogues, i18n } from './i18n'
import { RecentPlayList } from './components/recent-play-list'
import { describe, expect, it } from 'vitest'
import type { ScoreRow } from './api/types'
import { groupRecentPlays } from './recent-plays'

function play(id: string, fields: Partial<ScoreRow> = {}): ScoreRow {
  return {
    id,
    songId: 'song',
    difficultyId: 17,
    course: 'Oni',
    side: 'single',
    level: 10,
    title: '2000',
    titleTranslations: {},
    source: 'official',
    score: 840000,
    good: 420,
    ok: 50,
    bad: 10,
    max_combo: 100,
    drumroll: 7,
    ClearStatus: 1,
    submittedAt: '2026-12-12T12:00:00Z',
    isLatest: true,
    hasReplay: true,
    replayPlayable: true,
    twoPlayer: false,
    remote: false,
    scoreUrl: '/official/scores/' + id,
    chartUrl: '/official/charts/song',
    ...fields,
  }
}

describe('recent plays on the overview', () => {
  it('groups before limiting the overview, keeping the latest row and every earlier score in order', () => {
    const repeated = Array.from({ length: 6 }, (_, i) => play(String(i)))
    const others = Array.from({ length: 6 }, (_, i) =>
      play('other' + i, { songId: String(i), difficultyId: i + 1 }),
    )
    const oldest = play('oldest', { score: 880000 })
    const rows = [...repeated, ...others, oldest]
    const groups = groupRecentPlays(rows)
    expect(groups.map((g) => g.latest.id)).toEqual([
      '0',
      'other0',
      'other1',
      'other2',
      'other3',
      'other4',
    ])
    expect(groups[0].latest).toBe(repeated[0])
    expect(groups[0].earlier).toEqual([...repeated.slice(1), oldest])
    expect(groups[0].peak).toBe(880000)
    expect(groups[1].earlier).toEqual([])
  })

  it.each<Partial<ScoreRow>>([
    { source: 'fanmade' },
    { songId: 'different' },
    { difficultyId: 18 },
    { course: 'Edit' },
    { side: 'p1' },
    { side: 'p2' },
    { isLatest: false },
  ])('does not mix distinct chart blocks or versions %o', (fields) => {
    expect(groupRecentPlays([play('a'), play('b', fields)])).toHaveLength(2)
  })

  it.each<Partial<ScoreRow>>([
    { isLatest: false },
    { difficultyId: undefined },
    { difficultyId: 0 },
    { difficultyId: -1 },
    { difficultyId: Number.MAX_SAFE_INTEGER + 1 },
  ])('does not combine plays when a version cannot be identified %o', (fields) => {
    expect(groupRecentPlays([play('a', fields), play('b', fields)])).toHaveLength(2)
  })

  it('only considers the observed rows, even if a row has lifetime aggregates', () => {
    const latest = play('new', { score: 910000, playCount: 129 })
    const previous = play('before', { score: 730000 })
    expect(groupRecentPlays([latest, previous])).toEqual([
      { latest, earlier: [previous], peak: 910000 },
    ])
    expect(groupRecentPlays([])).toEqual([])
  })
})

it('marks the plays made by two together, each by itself', async () => {
  setAreaCatalogues(catalogues)
  await i18n.changeLanguage('zh-Hans')
  const marks = (rows: ScoreRow[]) =>
    renderToStaticMarkup(createElement(RecentPlayList, { rows })).split('双人').length - 1
  expect(marks([play('a'), play('b')])).toBe(0)
  expect(marks([play('a', { twoPlayer: true }), play('b')])).toBe(1)
  // On two machines it is said so.
  const remote = renderToStaticMarkup(
    createElement(RecentPlayList, { rows: [play('a', { twoPlayer: true, remote: true })] }),
  )
  expect(remote).toContain('远程双人')
  // Under "earlier plays" of the same chart as well.
  const html = renderToStaticMarkup(
    createElement(RecentPlayList, { rows: [play('a'), play('b', { twoPlayer: true })] }),
  )
  expect(html.indexOf('双人')).toBeGreaterThan(html.indexOf('<details'))
})

it('links each play once and labels the actual recent window rather than a lifetime best', async () => {
  setAreaCatalogues(catalogues)
  await i18n.changeLanguage('zh-Hans')
  const rows = [
    play('latest'),
    play('previous', { score: 890000 }),
    play('older', { isLatest: false, score: 940000 }),
  ]
  const html = renderToStaticMarkup(createElement(RecentPlayList, { rows }))
  expect(html).toContain('按最近 3 次游玩统计')
  expect(html).toContain('本谱 2 次 · 最高 890,000')
  expect(html).toContain('旧版本')
  expect(html.split('<details')).toHaveLength(2)
  for (const row of rows) expect(html.split('href="' + row.scoreUrl + '"')).toHaveLength(2)
  expect(html.indexOf('href="/official/scores/latest"')).toBeLessThan(html.indexOf('<details'))
  expect(html.slice(html.indexOf('<details'), html.indexOf('</details>'))).toContain(
    'href="/official/scores/previous"',
  )
})
