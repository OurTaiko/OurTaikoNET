import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { ArrowFatUpIcon } from '@phosphor-icons/react'
import type { ChartBase } from '../api/types'
import { chartText } from '../chart-language'
import { ChartStatusBadge } from '../chart-status'
import { supportsChart } from '../courses'
import { coverSource } from '../cover'
import { formatConstant } from '../difficulty-constants'
import { LevelChips } from './difficulty-badges'
import { SongCover, formatBpm, formatDuration } from './song-cover'
import { compactNumber } from './vote-control'

/** The highest main constant among a chart's blocks (a branching block by its master route). */
export function topConstant(chart: Pick<ChartBase, 'difficulties'>): number | undefined {
  const rated = chart.difficulties
    .map((d) => (d.constants?.find((r) => r.route === 'master') ?? d.constants?.[0])?.mainConstant)
    .filter((value): value is number => value !== undefined)
  return rated.length ? Math.max(...rated) : undefined
}

/**
 * A chart as a row of the list mode: for comparing charts by their numbers, where the tile
 * (ChartCard) is for looking around. The courses, the highest main constant, the tempo, the
 * length and the upvotes each keep their column, so they line up down the list.
 */
export function ChartRow({ chart }: { chart: ChartBase & { hasFiles?: boolean } }) {
  const { t, i18n } = useTranslation()
  if (!supportsChart(chart)) return null
  const text = chartText(chart, i18n.resolvedLanguage)
  const constant = topConstant(chart)
  const bpm = formatBpm(chart.bpm)
  return (
    <Link
      to={`/charts/${chart.id}`}
      data-testid="chart-row"
      className="group flex items-center gap-3 rounded-[16px] px-2 py-2 outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring"
    >
      <SongCover
        image={coverSource(chart)}
        categoryIds={chart.categoryIds}
        className="size-12 shrink-0 rounded-[10px]"
      />
      <span className="min-w-0 flex-1">
        <span className="flex min-w-0 items-center gap-2">
          <span className="truncate text-sm font-bold" title={text.title}>
            {text.title}
          </span>
          <ChartStatusBadge status={chart.status} />
        </span>
        <span className="block truncate text-xs text-muted-foreground">
          {text.subtitle || chart.maker}
        </span>
      </span>
      <span className="hidden w-44 shrink-0 sm:block">
        <LevelChips difficulties={chart.difficulties} oneRow />
      </span>
      <span
        className="w-12 shrink-0 text-right text-sm font-bold tabular-nums"
        title={t('constants.main')}
      >
        <span className="sr-only">{t('constants.main')} </span>
        {constant !== undefined ? formatConstant(constant) : '—'}
      </span>
      <span className="hidden w-24 shrink-0 text-right text-xs text-muted-foreground tabular-nums md:block">
        {bpm ? `${bpm} BPM` : '—'}
      </span>
      <span className="hidden w-12 shrink-0 text-right text-xs text-muted-foreground tabular-nums md:block">
        {chart.hasFiles !== false && chart.duration > 0 ? formatDuration(chart.duration) : '—'}
      </span>
      <span
        className="inline-flex w-12 shrink-0 items-center justify-end gap-1 text-xs text-muted-foreground tabular-nums"
        title={t('interactions.upvotesExact', { count: chart.upvotes })}
      >
        <ArrowFatUpIcon aria-hidden="true" className="size-3.5" />
        <span className="sr-only">{t('interactions.upvote')}</span>
        {compactNumber(chart.upvotes, i18n.resolvedLanguage ?? '')}
      </span>
    </Link>
  )
}
