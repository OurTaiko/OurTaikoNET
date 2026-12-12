import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import type { Difficulty } from '../api/types'
import { i18n } from '../i18n'
import { scoreKeys } from '../queries/scores'
import { setArea } from '../source'
import { MyRecord } from './my-record'

const difficulty = { id: 17, course: 'Oni', side: 'single', level: 10 } as unknown as Difficulty

function record(signedIn: boolean, items?: object[]) {
  setArea('fanmade')
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  client.setQueryData(['session'], { user: signedIn ? { id: 'player' } : null })
  if (items)
    client.setQueryData(scoreKeys.bestOfBlock('player', 17), { items, total: items.length })
  const html = renderToStaticMarkup(
    h(QueryClientProvider, { client }, h(MemoryRouter, null, h(MyRecord, { difficulty }))),
  )
  client.clear()
  return html
}

it('shows the best score with the best crown and the play count, linked to that play', () => {
  const html = record(true, [
    { id: 'best play', score: 903700, ClearStatus: 1, bestClearStatus: 2, playCount: 9 },
  ])
  expect(html).toContain('href="/scores/best%20play"')
  expect(html).toContain('903,700')
  expect(html).toContain(i18n.t('record.plays', { n: 9 }))
  // The crown is the best of the block's plays, not that of the best score.
  expect(html).toContain(`title="${i18n.t('plays.crown.fullCombo')}"`)
})

it('says so when the block is not played yet, and shows nothing to a visitor', () => {
  expect(record(true, [])).toContain(i18n.t('record.none'))
  expect(record(false, [])).toBe('')
  expect(record(true)).toBe('')
})
