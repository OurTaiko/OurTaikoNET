import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { setAreaCatalogues } from '@sitekit/i18n'
import type { PlayerStats } from '@players/api/types'
import { catalogues, i18n } from '@players/i18n'
import { playerKeys } from '@players/queries'
import { PlayerStatsPanel } from './player-stats'

function panel(stats: PlayerStats | undefined) {
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  if (stats) client.setQueryData(playerKeys.stats('player'), stats)
  const html = renderToStaticMarkup(
    createElement(
      QueryClientProvider,
      { client },
      createElement(PlayerStatsPanel, { id: 'player' }),
    ),
  )
  client.clear()
  return html
}

const days = Array.from({ length: 30 }, (_, index) => ({
  date: `2026-11-${String(index + 1).padStart(2, '0')}`,
  plays: index === 29 ? 4 : index === 10 ? 1 : 0,
}))
const stats: PlayerStats = {
  plays: 1286,
  blocks: 426,
  cleared: 300,
  fullCombo: 158,
  allGood: 32,
  levels: [
    { level: 10, blocks: 40, cleared: 20, fullCombo: 5, allGood: 1 },
    { level: 9, blocks: 80, cleared: 70, fullCombo: 30, allGood: 6 },
  ],
  days,
  sources: [],
}

it('shows the crowns, a bar for each of the thirty days and the star levels hardest first', async () => {
  setAreaCatalogues(catalogues)
  await i18n.changeLanguage('zh-Hans')
  const html = panel(stats)
  for (const value of ['426', '300', '158', '32']) expect(html).toContain(`>${value}</dd>`)
  expect(html.match(/<title>/g)).toHaveLength(30)
  expect(html).toContain('5 次游玩')
  expect(html).toContain('：4 次</title>')
  expect(html.indexOf('★10')).toBeLessThan(html.indexOf('★9'))
  // The widest level fills its bar; the others are drawn against it.
  expect(html).toContain('width:100%')
  expect(html).toContain('width:50%')
})

it('is left out for a player without plays or while the numbers are not there', () => {
  expect(panel({ ...stats, blocks: 0, levels: [] })).toBe('')
  expect(panel(undefined)).toBe('')
})
