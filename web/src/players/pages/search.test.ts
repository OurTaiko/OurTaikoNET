import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { setAreaCatalogues } from '@sitekit/i18n'
import { chartKeys } from '@sitekit/queries/charts'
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

function page(search: string, found: { official: number; fanmade: number } | null) {
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  const q = new URLSearchParams(search).get('q') ?? ''
  if (found) {
    for (const source of ['official', 'fanmade'] as const) {
      const items = Array.from({ length: Math.min(found[source], 24) }, (_, n) =>
        chart(`${source}${n}`),
      )
      client.setQueryData(
        chartKeys.list({ q, page: 1, pageSize: 24, order: 'relevance' }, false, source),
        { items, total: found[source] },
      )
      client.setQueryData(playlistKeys.list({ q, sort: 'favorites', page: 1 }, source), [])
    }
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
