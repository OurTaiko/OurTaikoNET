import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, it } from 'vitest'
import { setAreaCatalogues } from '@sitekit/i18n'
import { NotificationProvider } from '@sitekit/notifications'
import type { PlayerReport } from '@players/api/types'
import { catalogues, i18n } from '@players/i18n'
import { playerKeys } from '@players/queries'
import { reportPeriods } from '@players/report'
import { PlayerReportPanel } from './player-report'

beforeEach(async () => {
  setAreaCatalogues(catalogues)
  await i18n.changeLanguage('zh-Hans')
})

function panel(report: Partial<PlayerReport>) {
  const period = reportPeriods(new Date()).thisMonth
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } })
  client.setQueryData(playerKeys.report('player', period), {
    period,
    plays: 0,
    days: 0,
    blocks: 0,
    cleared: 0,
    fullCombo: 0,
    allGood: 0,
    top: [],
    sources: [],
    ...report,
  })
  const html = renderToStaticMarkup(
    h(
      QueryClientProvider,
      { client },
      h(NotificationProvider, {
        children: h(PlayerReportPanel, { id: 'player', nickname: 'Don' }),
      }),
    ),
  )
  client.clear()
  return html
}

it('shows the month’s numbers and the charts played most, each linked to its page', () => {
  const html = panel({
    plays: 42,
    days: 9,
    blocks: 17,
    fullCombo: 3,
    allGood: 1,
    top: [
      {
        source: 'official',
        chartId: 'abc',
        title: '吸哈2000',
        titleTranslations: {},
        course: 'Oni',
        side: 'single',
        level: 10,
        plays: 9,
        best: 881850,
        ClearStatus: 2,
      },
    ],
  })
  for (const value of ['42', '9', '17']) expect(html).toContain(`>${value}</dd>`)
  expect(html).toContain('href="/official/charts/abc"')
  expect(html).toContain('吸哈2000')
  expect(html).toContain('9 次')
  expect(html).toContain('881,850')
  expect(html).toContain('保存为图片')
  // This month is the choice taken.
  expect(html.match(/aria-checked="true"/g)).toHaveLength(1)
})

it('says so for a period without plays, and offers no picture of it', () => {
  const html = panel({})
  expect(html).toContain('这段时间没有游玩记录')
  expect(html).not.toContain('保存为图片')
})
