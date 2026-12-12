import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, it } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import { playerKeys } from '@players/queries'
import { CommunityActivity } from './community-activity'
import { chartKeys } from '@sitekit/queries/charts'
import { setArea } from '@sitekit/source'
import { HotWorks } from './hot-works'
import { useCarousel } from './carousel'

afterEach(() => setArea('fanmade'))

function hotWorks(entries: string[], recent: string[]) {
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  const key = chartKeys.list({ q: '', page: 1, pageSize: 14, order: 'hot' }, false, 'fanmade')
  const items = entries.map((id) => ({
    id,
    title: id,
    maker: 'Composer',
    difficulties: [{ course: id === 'tower' ? 'Tower' : 'Oni', side: 'single', level: 8 }],
  }))
  client.setQueryData(key, { items, total: items.length })
  const html = renderToStaticMarkup(
    createElement(QueryClientProvider, { client }, createElement(HotWorks, { recentIds: recent })),
  )
  client.clear()
  return html
}

it('keeps the hot order, skips unsupported and recent charts and links to the full Fanmade list', () => {
  setArea('official')
  const html = hotWorks(['new', 'z', 'tower', 'b', 'd', 'a', 'e'], ['new'])
  expect([...html.matchAll(/href="\/fanmade\/charts\/([^"]+)"/g)].map((match) => match[1])).toEqual(
    ['z', 'b', 'd', 'a'],
  )
  expect(html).toContain('href="/fanmade/?order=hot"')
})

it('offers no duplicate shelf when every hot chart is already on show', () => {
  expect(hotWorks(['new'], ['new'])).toBe('')
})

it('allows the main carousel to run while a secondary carousel waits for interaction', () => {
  function State() {
    const newest = useCarousel(10)
    const playlists = useCarousel(2, { autoplay: false })
    return JSON.stringify([newest.moving, playlists.moving, playlists.paused])
  }
  expect(renderToStaticMarkup(createElement(State))).toBe('[true,false,true]')
})

it('renders a long activity feed just once before the visitor starts scrolling it automatically', () => {
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  const items = Array.from({ length: 8 }, (_, index) => ({
    kind: 'upload',
    source: 'fanmade',
    at: '2026-11-15T12:13:14Z',
    user: { id: 'creator', nickname: 'Composer' },
    chart: { id: String(index), title: 'Title' },
  }))
  client.setQueryData(playerKeys.activity(), { items })
  const html = renderToStaticMarkup(
    createElement(
      QueryClientProvider,
      { client },
      createElement(MemoryRouter, {}, createElement(CommunityActivity)),
    ),
  )
  client.clear()
  expect(html.match(/href="\/fanmade\/charts\//g)).toHaveLength(items.length)
})
