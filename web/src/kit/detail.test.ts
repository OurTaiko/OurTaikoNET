import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { site } from '@fanmade/site'
import { site as official } from '@official/site'
import type { Chart } from '@official/api/types'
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

function detail(
  description: string,
  rated: boolean,
  owner: boolean,
  status = 'published',
  song?: Partial<Chart>,
) {
  setArea(song ? 'official' : 'fanmade')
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
    numberId: 1234,
    playCount: 7,
    upvotes: 0,
    downvotes: 0,
    commentCount: 0,
    duration: 120,
    bpm: 150,
    difficulties: [{ course: 'Oni', side: 'single', level: 8, maker: 'Author', constants }],
    ...song,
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
          { value: song ? official : site },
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

it('groups playback and the most useful song facts with the title', () => {
  const html = detail('Some notes', true, false)
  const header = html.slice(html.indexOf('<header'), html.indexOf('</header>'))
  expect(header).toContain('id="chart-title"')
  expect(header).toContain('150 BPM')
  expect(header).toContain('2:00')
  expect(header).toContain(i18n.t('interactions.playCount', { count: 7 }))
  expect(header).toContain(i18n.t('messages.previewChart'))
  expect(header).toContain(i18n.t('messages.downloadChartPackage'))
  // One live selection and one set of notes across breakpoints.
  expect(html.match(/data-testid="detail-difficulties"/g)).toHaveLength(1)
  expect(html.match(/Some notes/g)).toHaveLength(1)
})

it('only lists assigned official identifiers, once each', () => {
  const pending = detail('', true, false, 'published', { nijiiroId: null, officialId: null })
  expect(pending).not.toContain('data-testid="detail-nijiiro"')
  const assigned = detail('', true, false, 'published', { nijiiroId: 321, officialId: 'song-id' })
  expect(assigned).toContain('data-testid="detail-nijiiro">321</dd>')
  expect(assigned).toContain('song-id')
  expect(assigned.split(i18n.t('messages.nijiiroId'))).toHaveLength(2)
})

it('opens the chart area on the preview, with the image and playing it on tabs of their own', () => {
  const html = detail('', false, false)
  const area = html.slice(html.indexOf('data-testid="chart-activity"'))
  const tabs = area.match(/<button[^>]*role="tab"[^>]*>.*?<\/button>/gs) ?? []
  const chosen = (label: string) => {
    const named = tabs.filter((tab) => tab.endsWith(`>${label}</span></button>`))
    expect(named, label).toHaveLength(1)
    return named[0].includes('aria-selected="true"')
  }
  expect(chosen(i18n.t('messages.chartPreview'))).toBe(true)
  expect(chosen(i18n.t('messages.chartImage'))).toBe(false)
  expect(chosen(i18n.t('messages.playerTab'))).toBe(false)
})

it('keeps an entry without files free of empty difficulty lists and playback controls', () => {
  const html = detail('', false, false, 'published', { hasFiles: false, difficulties: [] })
  expect(html).not.toContain('data-testid="detail-difficulties"')
  expect(html).not.toContain('id="chart-difficulties-heading"')
  expect(html).not.toContain(i18n.t('messages.previewChart'))
  expect(html).not.toContain(i18n.t('messages.downloadChartPackage'))
  expect(html.split(i18n.t('messages.noFilesText'))).toHaveLength(2)
  expect(html).not.toContain('data-testid="chart-activity"')
  expect(html).toContain('id="chart-information-heading"')
  const manager = detail('', false, true, 'published', { hasFiles: false, difficulties: [] })
  expect(manager).toContain(i18n.t('messages.noFilesManagerText'))
  expect(manager.match(/href="\/charts\/abc\/update"/g)).toHaveLength(1)
})

it('keeps both sides, their makers and branching visible when no constants are available', () => {
  const html = detail('', false, false, 'published', {
    difficulties: [
      { course: 'Oni', level: 8, side: 'p1', maker: 'Left maker' },
      { course: 'Oni', level: 9, side: 'p2', maker: 'Right maker', branching: true },
    ],
  })
  const list = html.split('data-testid="detail-difficulties"')[1].split('</ul>')[0]
  expect(list.match(/<li\b/g)).toHaveLength(1)
  expect(list.match(/<button\b/g)).toHaveLength(2)
  expect(list).toContain(i18n.t('messages.oni') + ' 1P ★8')
  expect(list).toContain(i18n.t('messages.oni') + ' 2P ★9')
  expect(list).toContain('Left maker')
  expect(list).toContain('Right maker')
  expect(list).toContain(i18n.t('messages.hasBranching'))
  expect(list.match(/aria-pressed="true"/g)).toHaveLength(1)
  expect(list).not.toContain(i18n.t('constants.main'))
})

it('offers one shortcut per course and a separate choice for every playable part', () => {
  const difficulties = ['Easy', 'Normal', 'Hard', 'Oni', 'Edit'].flatMap((course) =>
    (['single', 'p1', 'p2'] as const).map((side) => ({ course, side, level: 8, maker: '' })),
  )
  const html = detail('', false, false, 'published', { difficulties })
  const shortcuts = html
    .split('aria-label="' + i18n.t('messages.selectDifficulty') + '"')[1]
    .split('</ul>')[0]
  const list = html.split('data-testid="detail-difficulties"')[1].split('</ul>')[0]
  expect(shortcuts.match(/<button\b/g)).toHaveLength(5)
  expect(shortcuts.match(/aria-current="true"/g)).toHaveLength(1)
  expect(list.match(/<li\b/g)).toHaveLength(5)
  expect(list.match(/<button\b/g)).toHaveLength(15)
  expect(list.match(/aria-pressed="true"/g)).toHaveLength(1)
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
