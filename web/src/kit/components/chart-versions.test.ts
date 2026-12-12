import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { i18n } from '../i18n'
import { chartKeys } from '../queries/charts'
import { setArea } from '../source'
import { ChartVersions } from './chart-versions'

it('lists a chart’s updates with their notes, and says when plays stopped counting', () => {
  setArea('fanmade')
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  client.setQueryData(chartKeys.versions('abc'), {
    version: 3,
    items: [
      { version: 3, note: '', scoresReset: true, createdAt: '2026-12-10T00:00:00Z' },
      {
        version: 2,
        note: 'Fixed the chorus',
        scoresReset: false,
        createdAt: '2026-12-01T00:00:00Z',
      },
    ],
  })
  const html = renderToStaticMarkup(
    h(QueryClientProvider, { client }, h(ChartVersions, { id: 'abc' })),
  )
  client.clear()
  expect(html).toContain(i18n.t('versions.versionN', { n: 3 }))
  expect(html).toContain('Fixed the chorus')
  expect(html).toContain(i18n.t('versions.noNote'))
  // Only the update that retired plays says so.
  expect(html.split(i18n.t('versions.scoresReset'))).toHaveLength(2)
  expect(html.indexOf('dateTime="2026-12-10')).toBeLessThan(html.indexOf('dateTime="2026-12-01'))
})

it('shows no log for a chart never updated', () => {
  setArea('fanmade')
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  client.setQueryData(chartKeys.versions('abc'), { version: 1, items: [] })
  const html = renderToStaticMarkup(
    h(QueryClientProvider, { client }, h(ChartVersions, { id: 'abc' })),
  )
  client.clear()
  expect(html).toBe('')
})
