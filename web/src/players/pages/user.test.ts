import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { setAreaCatalogues } from '@sitekit/i18n'
import type { PublicProfile, ScorePage, ScoreRow } from '@players/api/types'
import { catalogues, i18n } from '@players/i18n'
import { playerKeys } from '@players/queries'
import { ScoresTab } from './user'

const row = (id: string, twoPlayer: boolean, remote = false): ScoreRow => ({
  id,
  songId: 'song',
  course: 'Oni',
  side: 'single',
  level: 10,
  title: id,
  titleTranslations: {},
  source: 'fanmade',
  score: 840000,
  good: 420,
  ok: 50,
  bad: 10,
  max_combo: 100,
  drumroll: 7,
  ClearStatus: 1,
  submittedAt: '2026-12-12T12:00:00Z',
  isLatest: true,
  hasReplay: false,
  replayPlayable: false,
  twoPlayer,
  remote,
  scoreUrl: '/fanmade/scores/' + id,
  chartUrl: '/fanmade/charts/song',
})

it('marks the plays made by two together in the score table', async () => {
  setAreaCatalogues(catalogues)
  await i18n.changeLanguage('zh-Hans')
  const sources = [{ id: 'fanmade', name: 'Fanmade', site: '' }]
  const profile: PublicProfile = {
    user: { id: 'a', nickname: 'Don', avatarPath: '' } as PublicProfile['user'],
    nameplate: {} as PublicProfile['nameplate'],
    sources,
    profilesAvailable: true,
    totalsAvailable: true,
  }
  const page: ScorePage = {
    items: [row('alone', false), row('together', true), row('apart', true, true)],
    total: 3,
    page: 1,
    pageSize: 50,
    view: 'best',
    sort: 'level',
    sources: [],
  }
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  // What the table asks for when it is opened.
  client.setQueryData(
    playerKeys.scores('a', { view: 'best', sort: 'level', source: 'all', page: 1 }),
    page,
  )
  const html = renderToStaticMarkup(
    h(QueryClientProvider, { client }, h(ScoresTab, { id: 'a', profile })),
  )
  client.clear()
  const [alone, together, apart] = html.split('<tbody')[1].split('</tr>')
  expect(alone).toContain('/fanmade/scores/alone')
  expect(alone).not.toContain(i18n.t('plays.twoPlayer'))
  expect(together).toContain('/fanmade/scores/together')
  expect(together).toContain(i18n.t('plays.twoPlayer'))
  expect(together).not.toContain(i18n.t('plays.remoteTwoPlayer'))
  expect(apart).toContain('/fanmade/scores/apart')
  expect(apart).toContain(i18n.t('plays.remoteTwoPlayer'))
})
