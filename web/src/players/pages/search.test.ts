import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { setAreaCatalogues } from '@sitekit/i18n'
import type { Dan, SiteEvent } from '@sitekit/api/types'
import { chartKeys } from '@sitekit/queries/charts'
import { danListKey, eventListKey, titleCatalogKey } from '@sitekit/search/catalogs'
import { directQuery } from '@sitekit/search/text'
import { playlistKeys } from '@sitekit/queries/playlists'
import { setArea } from '@sitekit/source'
import { catalogues, i18n } from '@players/i18n'
import { SearchPage } from './search'

beforeEach(async () => {
  setArea('')
  setAreaCatalogues(catalogues)
  await i18n.changeLanguage('zh-Hans')
  vi.stubGlobal('localStorage', { getItem: () => '["旧搜索"]', setItem: () => {} })
})
afterEach(() => {
  vi.unstubAllGlobals()
  setArea('fanmade')
})

const chart = (id: string) => ({
  id,
  title: id,
  subtitle: '',
  categoryIds: [],
  bpm: 150,
  duration: 100,
  difficulties: [{ course: 'Oni', side: 'single', level: 10 }],
})

const dan = (id: string, fields: Partial<Dan> = {}) =>
  ({
    id,
    title: { zh: id },
    color: 0xff4040,
    code: 'AAAAAA',
    packs: [],
    formal: false,
    locked: false,
    songs: [],
    exams: [],
    rewards: {},
    fixedAt: null,
    ownerId: 'u1',
    owner: '谱师',
    ...fields,
  }) as unknown as Dan

const event = (id: string, name: string) =>
  ({ id, name, description: '', open: true, startsAt: null, entryCount: 3 }) as unknown as SiteEvent

type Found = {
  official: number
  fanmade: number
  dans?: Dan[]
  events?: Partial<Record<'official' | 'fanmade', SiteEvent[]>>
  titles?: object[]
  /** The chart each source has under the number or ID searched for. */
  lookups?: Partial<Record<'official' | 'fanmade', object>>
}

function seed(client: QueryClient, q: string, found: Found, pageSize: number) {
  for (const source of ['official', 'fanmade'] as const) {
    const items = Array.from({ length: Math.min(found[source], pageSize) }, (_, n) =>
      chart(`${source}${n}`),
    )
    client.setQueryData(
      chartKeys.list({ q, page: 1, pageSize, order: 'relevance' }, false, source),
      { items, total: found[source] },
    )
    const key = directQuery(q).chart
    if (key) client.setQueryData([source, 'charts', 'lookup', key], found.lookups?.[source] ?? null)
  }
}

function page(search: string, found: Found | null, parts: Record<string, Found> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  const q = new URLSearchParams(search).get('q') ?? ''
  if (found) {
    seed(client, q, found, 24)
    for (const [part, partFound] of Object.entries(parts)) seed(client, part, partFound, 3)
    for (const source of ['official', 'fanmade'] as const) {
      client.setQueryData(playlistKeys.list({ q, sort: 'favorites', page: 1 }, source), [])
      client.setQueryData(eventListKey(source), found.events?.[source] ?? [])
    }
    client.setQueryData(danListKey(), { dans: found.dans ?? [], mixedSources: false })
    client.setQueryData(titleCatalogKey(), { titles: found.titles ?? [] })
    client.setQueryData(['players', 'directory', { q, sort: 'active', page: 1, pageSize: 12 }], {
      items: [],
      total: 0,
      page: 1,
      pageSize: 12,
      profilesAvailable: true,
    })
  }
  const html = renderToStaticMarkup(
    h(
      QueryClientProvider,
      { client },
      h(MemoryRouter, { initialEntries: ['/search?' + search] }, h(SearchPage)),
    ),
  )
  client.clear()
  return html
}

const songs = (html: string, source: string) =>
  [...html.matchAll(new RegExp(`href="/${source}/charts/([^"]+)"`, 'g'))].map((match) => match[1])

it('shows a few songs of each source, the official ones first, with the way to all of them', () => {
  const html = page('q=2000', { official: 34, fanmade: 4 })
  expect(songs(html, 'official')).toHaveLength(6)
  expect(songs(html, 'fanmade')).toHaveLength(4)
  expect(html.indexOf('/official/charts/')).toBeLessThan(html.indexOf('/fanmade/charts/'))
  expect(html).toContain('href="/official/?q=2000"')
  expect(html).toContain('在官方曲库中查看全部 34 首')
  // All four of the other source are on show: nothing more to go to.
  expect(html).not.toContain('href="/fanmade/?q=2000"')
})

it('shows only the chosen kind, as many as were asked for', () => {
  const html = page('q=2000&tab=official', { official: 34, fanmade: 4 })
  expect(songs(html, 'official')).toHaveLength(24)
  expect(songs(html, 'fanmade')).toHaveLength(0)
  expect(html).toContain('aria-current="page"')
})

it('says so when nothing is found anywhere', () => {
  const html = page('q=nothing', { official: 0, fanmade: 0 })
  expect(html).toContain('没有找到与“nothing”相关的内容')
})

it('says so too when only the chosen kind found nothing', () => {
  const html = page('q=2000&tab=fanmade', { official: 34, fanmade: 0 })
  expect(html).toContain('没有找到与“2000”相关的内容')
  expect(songs(html, 'official')).toHaveLength(0)
})

it('offers what was searched before while nothing is asked', () => {
  const html = page('', null)
  expect(html).toContain('旧搜索')
  expect(html).not.toContain('aria-current="page"')
})

it('finds a 段位 course by its name, as the dojo does', () => {
  const html = page('q=2026六段', {
    official: 0,
    fanmade: 0,
    dans: [dan('2026六段', { id: 'd6', rewards: { dan: 10 } }), dan('2025五段')],
  })
  expect(html).toContain('href="/dans/d6"')
  expect(html).not.toContain('2025五段')
  expect(html).not.toContain('没有找到')
  expect(html).toContain('data-testid="search-dans"')
})

it('finds the courses that hold a song, with the songs of both sources', () => {
  const html = page('q=幽玄', {
    official: 2,
    fanmade: 1,
    dans: [
      dan('十段', {
        id: 'ten',
        songs: [{ title: '幽玄ノ乱', subtitle: '', hidden: false }] as never,
      }),
      dan('九段', {
        id: 'nine',
        songs: [{ title: '幽玄ノ乱', subtitle: '', hidden: true }] as never,
      }),
    ],
  })
  expect(songs(html, 'official')).toHaveLength(2)
  expect(songs(html, 'fanmade')).toHaveLength(1)
  expect(html).toContain('href="/dans/ten"')
  // A hidden song does not give its course away to whoever cannot see it.
  expect(html).not.toContain('href="/dans/nine"')
})

it('finds the pages of the site, those the visitor may open, under the tab of everything', () => {
  const found = { official: 0, fanmade: 0 }
  const html = page('q=编辑器', found)
  expect(html).toContain('data-testid="search-pages"')
  expect(html).toContain('href="/edit"')
  expect(html).toContain('谱面编辑器')
  expect(html).not.toContain('没有找到')
  expect(page('q=编辑器&tab=titles', found)).not.toContain('search-pages')
  // Signed out: none of their own pages.
  expect(page('q=改名牌', found)).toContain('没有找到')
})

it('finds titles and events', () => {
  const html = page('q=夏祭', {
    official: 0,
    fanmade: 0,
    titles: [
      {
        id: 't1',
        name: '夏祭达人',
        nameTranslations: {},
        description: '',
        obtain: '',
        ownerName: '',
      },
    ],
    events: { fanmade: [event('summer', '2026 夏祭谱面大赛'), event('winter', '冬季赛')] },
  })
  expect(html).toContain('href="/titles?q=%E5%A4%8F%E7%A5%AD%E8%BE%BE%E4%BA%BA"')
  expect(html).toContain('href="/events/summer"')
  expect(html).not.toContain('href="/events/winter"')
})

it('leads to the course a code names and the chart a number names', () => {
  const byCode = page('q=abc123', {
    official: 0,
    fanmade: 0,
    dans: [dan('七段', { id: 'seven', code: 'ABC123' })],
  })
  expect(byCode).toContain('data-testid="search-direct"')
  expect(byCode).toContain('href="/dans/seven"')
  // Shown once, among the hits.
  expect(byCode.split('href="/dans/seven"')).toHaveLength(2)

  const byNumber = page('q=%23512', {
    official: 0,
    fanmade: 0,
    lookups: { fanmade: chart('f512') },
  })
  expect(byNumber).toContain('data-testid="search-direct"')
  expect(songs(byNumber, 'fanmade')).toEqual(['f512'])
})

it('offers what the parts of the text find when the whole finds nothing', () => {
  const html = page(
    'q=xyz六段',
    { official: 0, fanmade: 0, dans: [dan('六段', { id: 'six' })] },
    { 六段: { official: 0, fanmade: 0 }, xyz: { official: 0, fanmade: 0 } },
  )
  expect(html).toContain('没有找到与“xyz六段”相关的内容')
  expect(html).toContain('下面是拆开搜索后找到的相近内容')
  expect(html).toContain('data-testid="search-related"')
  expect(html).toContain('href="/dans/six"')
  expect(html).toContain('href="/search?q=%E5%85%AD%E6%AE%B5"')
})
