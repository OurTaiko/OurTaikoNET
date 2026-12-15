import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { site } from '@fanmade/site'
import { setArea } from './source'
import { Detail } from './pages'
import { NotificationProvider } from './notifications'
import { SiteProvider } from './site'
import { chartKeys } from './queries/charts'
import { i18n } from './i18n'

// The comments panel measures the browser window on mount.
vi.mock('./comments', async (load) => ({
  ...(await load<typeof import('./comments')>()),
  CommentSection: () => null,
}))

function detail(description: string, rated: boolean, owner: boolean, status = 'published') {
  setArea('fanmade')
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  const constants = rated
    ? [
        {
          route: 'unbranched',
          mainConstant: 8,
          subConstant75: 7,
          subConstant99: 9,
          stamina: 8,
          handspeed: 9,
          burst: 8,
          rhythm: 7,
          complex: 8,
        },
      ]
    : []
  client.setQueryData(chartKeys.detail('abc', ''), {
    id: 'abc',
    title: 'Example',
    description,
    maker: 'Author',
    ownerId: 'owner',
    owners: [],
    createdAt: '2026-12-01',
    publishedAt: status === 'draft' ? null : '2026-12-01',
    status,
    updateAt: '2026-12-01',
    categoryIds: [],
    upvotes: 0,
    downvotes: 0,
    commentCount: 0,
    duration: 120,
    bpm: 150,
    difficulties: [{ course: 'Oni', side: 'single', level: 8, maker: 'Author', constants }],
  })
  client.setQueryData(['session'], { user: owner ? { id: 'owner' } : null })
  const route = h(Route, { path: '/charts/:id', element: h(Detail) })
  const html = renderToStaticMarkup(
    h(
      QueryClientProvider,
      { client },
      h(
        MemoryRouter,
        { initialEntries: ['/charts/abc'] },
        h(
          SiteProvider,
          { value: site },
          h(NotificationProvider, { children: h(Routes, null, route) }),
        ),
      ),
    ),
  )
  client.clear()
  return html
}

it.each(['', ' \n\t　'])(
  'omits empty notes (%j) while keeping difficulties and constants',
  (description) => {
    const html = detail(description, true, false)
    expect(html).not.toContain('>' + i18n.t('messages.notes') + '</h2>')
    expect(html).toContain('id="chart-difficulties-heading"')
    expect(html).toContain('>' + i18n.t('constants.title') + '</h2>')
    expect(html).not.toContain('data-testid="chart-manage"')
  },
)

it('keeps management available to owners when neither notes nor constants exist', () => {
  const html = detail('', false, true)
  expect(html).not.toContain('>' + i18n.t('messages.notes') + '</h2>')
  expect(html).not.toContain('>' + i18n.t('constants.title') + '</h2>')
  expect(html).toContain('data-testid="chart-manage"')
  expect(html).toContain('id="chart-difficulties-heading"')
})

it('keeps what an owner manages off the page until its button is pressed', () => {
  const html = detail('Some notes', true, true)
  // One button among the page's actions; the list is a dialog's (chart-manage.test.ts).
  expect(html.split('data-testid="chart-manage"').length).toBe(2)
  expect(html).toContain('aria-label="' + i18n.t('messages.manageChart') + '"')
  expect(html).not.toContain('data-testid="chart-manage-list"')
  expect(html).not.toContain(i18n.t('messages.deleteChart'))
})

it.each([true, false])(
  'preserves multiline notes and unique section labels (rated: %s)',
  (rated) => {
    const html = detail('First line\nSecond line', rated, false)
    expect(html).toContain('First line\nSecond line')
    const headings = Array.from(html.matchAll(/<h2 id="([^"]+)"[^>]*>([^<]+)<\/h2>/g))
      .filter(([, , text]) => text === i18n.t('messages.notes'))
      .map(([, id]) => id)
    expect(headings.length).toBeGreaterThan(0)
    expect(new Set(headings).size).toBe(headings.length)
    for (const id of headings) expect(html).toContain('aria-labelledby="' + id + '"')
  },
)

it("puts the difficulties and constants before the chart's facts", () => {
  const html = detail('Some notes', true, false)
  const at = (text: string) => html.indexOf(text)
  expect(at('id="chart-difficulties-heading"')).toBeGreaterThan(-1)
  expect(at('id="chart-difficulties-heading"')).toBeLessThan(at('id="chart-information-heading"'))
  expect(at('>' + i18n.t('constants.title') + '</h2>')).toBeLessThan(
    at('id="chart-information-heading"'),
  )
})

it('tells the owner of a chart not on show what it is, and what they may do with it', () => {
  const button = (key: Parameters<typeof i18n.t>[0]) => '>' + i18n.t(key) + '</button>'
  const draft = detail('', false, true, 'draft')
  expect(draft).toContain('data-testid="chart-status-notice"')
  expect(draft).toContain(i18n.t('chartStatus.title.draft'))
  expect(draft).toContain(button('chartStatus.move.published'))
  // Hidden by a manager: only a manager brings it back.
  const locked = detail('', false, true, 'hidden-by-admin')
  expect(locked).toContain(i18n.t('chartStatus.askManager'))
  expect(locked).not.toContain(button('chartStatus.move.published'))
  // Published: no notice. Hiding it is among what its owner manages (chart-manage.test.ts).
  const shown = detail('', false, true)
  expect(shown).not.toContain('data-testid="chart-status-notice"')
})
