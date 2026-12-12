import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, it } from 'vitest'
import { setAreaCatalogues } from '@sitekit/i18n'
import { NotificationProvider } from '@sitekit/notifications'
import { chartKeys } from '@sitekit/queries/charts'
import { setArea } from '@sitekit/source'
import { catalogues, i18n } from '@players/i18n'
import { FollowButton } from './follow-button'
import { FollowedCharts } from './followed-charts'

beforeEach(async () => {
  setArea('')
  setAreaCatalogues(catalogues)
  await i18n.changeLanguage('zh-Hans')
})

function draw(
  viewer: string | null,
  node: ReturnType<typeof h>,
  seed?: (client: QueryClient) => void,
) {
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  client.setQueryData(['session'], { user: viewer ? { id: viewer } : null })
  seed?.(client)
  const html = renderToStaticMarkup(
    h(QueryClientProvider, { client }, h(NotificationProvider, { children: node })),
  )
  client.clear()
  return html
}

const button = (viewer: string | null, followed: boolean | null) =>
  draw(
    viewer,
    h(FollowButton, {
      userId: 'maker',
      follows: followed === null ? undefined : { followers: 12, following: 3, followed },
    }),
  )

it('offers to follow a player, or says they are followed, with how many follow them', () => {
  expect(button('me', false)).toContain('>关注</button>')
  expect(button('me', false)).toContain('12 位关注者')
  const followed = button('me', true)
  expect(followed).toContain('已关注')
  expect(followed).toContain('aria-pressed="true"')
})

it('shows only the count to a visitor and on the player’s own page, and nothing without an answer', () => {
  for (const html of [button(null, false), button('maker', false)]) {
    expect(html).toContain('12 位关注者')
    expect(html).not.toContain('<button')
  }
  expect(button('me', null)).toBe('')
})

const chart = (id: string, createdAt: string) => ({
  id,
  title: id,
  subtitle: '',
  categoryIds: [],
  bpm: 150,
  duration: 100,
  createdAt,
  difficulties: [{ course: 'Oni', side: 'single', level: 8 }],
})

function feed(viewer: string | null, found: Record<'fanmade' | 'official', object[]>) {
  return draw(viewer, h(FollowedCharts), (client) => {
    for (const source of ['fanmade', 'official'] as const)
      client.setQueryData(
        chartKeys.list({ q: '', page: 1, pageSize: 6, following: 'yes' }, false, source),
        { items: found[source], total: found[source].length },
      )
  })
}

it('lists the newest charts of followed makers from both sources together', () => {
  const html = feed('me', {
    fanmade: [chart('new', '2026-12-10T00:00:00Z'), chart('old', '2026-11-01T00:00:00Z')],
    official: [chart('middle', '2026-12-01T00:00:00Z')],
  })
  const ids = [...html.matchAll(/href="\/(?:fanmade|official)\/charts\/([^"]+)"/g)].map((m) => m[1])
  expect(ids).toEqual(['new', 'middle', 'old'])
  expect(html).toContain('关注动态')
})

it('is left out for a visitor and while there is nothing to show', () => {
  expect(feed(null, { fanmade: [chart('new', '2026-12-10T00:00:00Z')], official: [] })).toBe('')
  expect(feed('me', { fanmade: [], official: [] })).toBe('')
})
