import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router-dom'
import { expect, it } from 'vitest'
import type { ChartBase } from '../api/types'
import { ChartRow, topConstant } from './chart-row'
import { SongCover } from './song-cover'

const route = (name: string, mainConstant: number) => ({ route: name, mainConstant })
const chart = (difficulties: object[]) =>
  ({
    id: 'abc',
    title: 'Example',
    subtitle: '',
    maker: 'Charter',
    categoryIds: [],
    bpm: 85.00004577636719,
    duration: 135,
    upvotes: 12,
    difficulties,
  }) as unknown as ChartBase

it('takes the highest main constant, a branching block by its master route', () => {
  const blocks = [
    {
      course: 'Oni',
      side: 'single',
      level: 9,
      constants: [route('normal', 12), route('master', 9.4)],
    },
    { course: 'Hard', side: 'single', level: 6, constants: [route('unbranched', 6.2)] },
    { course: 'Easy', side: 'single', level: 2 },
  ]
  expect(topConstant(chart(blocks))).toBe(9.4)
  expect(topConstant(chart([{ course: 'Oni', side: 'single', level: 9 }]))).toBeUndefined()
})

it('writes a chart as a row with its numbers, and a dash for a constant it has not', () => {
  const row = (difficulties: object[]) =>
    renderToStaticMarkup(h(MemoryRouter, null, h(ChartRow, { chart: chart(difficulties) })))
  const html = row([
    { course: 'Oni', side: 'single', level: 9, constants: [route('unbranched', 9.45)] },
  ])
  expect(html).toContain('href="/charts/abc"')
  expect(html).toContain('9.5')
  expect(html).toContain('85 BPM')
  expect(html).toContain('2:15')
  expect(html).toContain('Charter')
  expect(row([{ course: 'Oni', side: 'single', level: 9 }])).toContain('—')
})

it('writes the name over the drawn cover of a song without a picture, only when given one', () => {
  expect(renderToStaticMarkup(h(SongCover, { title: '曲名' }))).toContain('>曲名</span>')
  expect(renderToStaticMarkup(h(SongCover, {}))).not.toContain('line-clamp-3')
})
