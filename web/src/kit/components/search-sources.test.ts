import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it } from 'vitest'
import { setArea, type SourceId } from '../source'
import { chartKeys } from '../queries/charts'
import { SearchSources } from './search-sources'

afterEach(() => setArea('fanmade'))

function links(source: SourceId, total: number | undefined, otherCount?: number) {
  setArea(source)
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  const query = { q: '2000', course: 'Oni', page: 1, pageSize: 1 }
  if (otherCount !== undefined) {
    const other = source === 'official' ? 'fanmade' : 'official'
    client.setQueryData(chartKeys.list(query, false, other), {
      items: [{ id: 'abc', title: '吸哈2000' }],
      total: otherCount,
    })
  }
  const params = new URLSearchParams('q=2000&course=Oni&page=4&event=old')
  const html = renderToStaticMarkup(
    createElement(QueryClientProvider, { client }, createElement(SearchSources, { params, total })),
  )
  client.clear()
  return html
}

describe('public search across the two libraries', () => {
  it('links to a single match when the active library has none', () => {
    const html = links('fanmade', 0, 1)
    expect(html).toContain('href="/official/?q=2000&amp;course=Oni"')
    expect(html).toContain('href="/official/charts/abc"')
    expect(html).toContain('吸哈2000')
  })
  it.each([
    [1, 1],
    [0, 2],
    [0, 0],
    [undefined, 1],
    [0, undefined],
  ])('offers the other library without assuming a unique result (%s, %s)', (current, other) => {
    const html = links('official', current, other)
    expect(html).toContain('href="/fanmade/?q=2000&amp;course=Oni"')
    expect(html).not.toContain('/charts/abc')
  })
})
