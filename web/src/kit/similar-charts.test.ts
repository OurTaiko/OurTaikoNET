import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { site } from '@fanmade/site'
import type { ChartBase, Difficulty, DifficultyConstants } from './api/types'
import { SimilarCharts } from './components/similar-charts'
import { DifficultyConstants as ConstantsPanel } from './difficulty-constants'
import { strongest } from './discovery-filters'
import { i18n } from './i18n'
import { chartKeys } from './queries/charts'
import { similarFilters } from './similar-charts'
import { SiteProvider } from './site'
import { setArea } from './source'

const route = (over: Partial<DifficultyConstants> = {}): DifficultyConstants => ({
  route: 'unbranched',
  mainConstant: 12.1,
  subConstant75: 11,
  subConstant99: 13,
  stamina: 11.4,
  handspeed: 12.4,
  burst: 13.3,
  rhythm: 14,
  complex: 11.5,
  ...over,
})
const block = (constants: DifficultyConstants[], course = 'Oni') =>
  ({ course, side: 'single', level: 10, maker: '', constants }) as unknown as Difficulty

describe('the strongest skill of a route', () => {
  it('is the highest dimension, every one of a tie, and none when all are zero', () => {
    expect(strongest(route())).toEqual(['rhythm'])
    expect(strongest(route({ burst: 14 }))).toEqual(['burst', 'rhythm'])
    expect(strongest(route({ stamina: 0, handspeed: 0, burst: 0, rhythm: 0, complex: 0 }))).toEqual(
      [],
    )
  })
  it('is named on the constants panel', () => {
    const html = renderToStaticMarkup(h(ConstantsPanel, { difficulty: block([route()]) }))
    expect(html).toContain(`<strong>${i18n.t('constants.rhythm')}</strong>`)
  })
})

describe('the filters for charts like a block', () => {
  it('keeps the course and skill and reaches 0.3 either side of the written constant', () => {
    expect(similarFilters(block([route()], 'Edit'))).toEqual({
      course: 'Edit',
      minConstant: '11.8',
      maxConstant: '12.4',
      focus: 'rhythm',
    })
    // 9.45 is written 9.5.
    expect(similarFilters(block([route({ mainConstant: 9.45 })]))).toMatchObject({
      minConstant: '9.2',
      maxConstant: '9.8',
    })
  })
  it('stays within the scale', () => {
    expect(similarFilters(block([route({ mainConstant: 0.1 })]))).toMatchObject({
      minConstant: '0.0',
      maxConstant: '0.4',
    })
    expect(similarFilters(block([route({ mainConstant: 15.4 })]))).toMatchObject({
      minConstant: '15.1',
      maxConstant: '15.5',
    })
  })
  it('goes by the master route, and has nothing for a block without constants', () => {
    const branching = block([
      route({ route: 'normal', mainConstant: 5 }),
      route({ route: 'master', mainConstant: 10, stamina: 15 }),
    ])
    expect(similarFilters(branching)).toMatchObject({ minConstant: '9.7', focus: 'stamina' })
    expect(similarFilters(block([]))).toBeUndefined()
    expect(similarFilters(undefined)).toBeUndefined()
  })
})

function similar(ids: string[], difficulty = block([route()])) {
  setArea('fanmade')
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  const chart = { id: 'self', title: 'Self', difficulties: [difficulty] } as unknown as ChartBase
  const filters = similarFilters(difficulty)
  if (filters) {
    const items = ids.map((id) => ({
      ...chart,
      id,
      title: id,
      subtitle: '',
      maker: '',
      categoryIds: [],
      upvotes: 0,
      downvotes: 0,
      commentCount: 0,
      playCount: 0,
      bpm: 150,
      duration: 100,
    }))
    client.setQueryData(
      chartKeys.list({ q: '', page: 1, pageSize: 7, order: 'hot', ...filters }, false),
      { items, total: items.length },
    )
  }
  const html = renderToStaticMarkup(
    h(
      QueryClientProvider,
      { client },
      h(
        MemoryRouter,
        null,
        h(SiteProvider, { value: site }, h(SimilarCharts, { chart, difficulty })),
      ),
    ),
  )
  client.clear()
  return html
}

describe('similar charts under a chart', () => {
  it('lists up to six others, never the chart itself, and links to the same search', () => {
    const html = similar(['a', 'self', 'b', 'c', 'd', 'e', 'f'])
    const ids = [...html.matchAll(/href="\/charts\/([^"]+)"/g)].map((match) => match[1])
    expect([...new Set(ids)]).toEqual(['a', 'b', 'c', 'd', 'e', 'f'])
    expect(html).toContain(
      'href="/?course=Oni&amp;minConstant=11.8&amp;maxConstant=12.4&amp;focus=rhythm&amp;order=hot"',
    )
  })
  it('is left out when nothing else is like it or the block has no constants', () => {
    expect(similar(['self'])).toBe('')
    expect(similar(['a'], block([]))).toBe('')
  })
})
