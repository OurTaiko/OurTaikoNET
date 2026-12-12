import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { site as fanmade } from '@fanmade/site'
import { site as official } from '@official/site'
import { setArea } from './source'
import { Library } from './pages'
import { SiteProvider } from './site'
import { chartKeys } from './queries/charts'
import { readChartFilters } from './chart-filters'

function library(
  search: string,
  props: Parameters<typeof Library>[0] = {},
  source: 'official' | 'fanmade' = 'fanmade',
) {
  setArea(source)
  const site = source === 'official' ? official : fanmade
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  const params = new URLSearchParams(search)
  const q = params.get('q') ?? ''
  const query = {
    q,
    page: 1,
    pageSize: 24,
    owner: '',
    ...readChartFilters(params, site.chartOrders),
    ...site.readExtraFilters?.(params),
  }
  client.setQueryData(chartKeys.list(query, false), { items: [], total: 0 })
  client.setQueryData(
    chartKeys.list(
      { q, page: 1, pageSize: 1 },
      false,
      source === 'official' ? 'fanmade' : 'official',
    ),
    {
      items: [{ id: 'abc', title: '吸哈2000' }],
      total: 1,
    },
  )
  const html = renderToStaticMarkup(
    h(
      QueryClientProvider,
      { client },
      h(
        MemoryRouter,
        { initialEntries: ['/?' + search] },
        h(SiteProvider, { value: site }, h(Library, props)),
      ),
    ),
  )
  client.clear()
  return html
}

it('shows the official chart from a public Fanmade search with no matches', () => {
  expect(library('q=吸哈2000')).toContain('href="/official/charts/abc"')
})
it('does not offer another source for browsing, personal or embedded libraries', () => {
  for (const html of [
    library(''),
    library('q=++'),
    library('q=2000&owner=abc'),
    library('q=2000', { embedded: true }),
    library('q=2000', { mine: true }),
  ]) {
    expect(html).not.toContain('href="/official/')
  }
})

it.each(['fanmade', 'official'] as const)(
  'loads advanced bounds from a shared URL on %s',
  (source) => {
    const html = library('minConstant=9.5&maxBpm=185&focus=burst', {}, source)
    expect(html).toContain('value="9.5"')
    expect(html).toContain('value="185"')
    expect(html).toContain('data-value="burst"')
  },
)
