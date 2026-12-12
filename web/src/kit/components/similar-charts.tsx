import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { CaretRightIcon } from '@phosphor-icons/react'
import type { ChartBase, Difficulty } from '../api/types'
import { blockName, supportsChart } from '../courses'
import { cn } from '../lib/utils'
import { chartQueries } from '../queries/charts'
import { similarFilters } from '../similar-charts'
import { SiteChartCard } from './chart-card'

const shown = 6

/**
 * Under a chart: a few of the same source's charts like the chosen block (similarFilters), the
 * most liked first, and a way to all of them in the library. Nothing for a block without
 * constants, or when no other chart is like it.
 */
export function SimilarCharts({
  chart,
  difficulty,
  className,
}: {
  chart: ChartBase
  difficulty: Difficulty | undefined
  className?: string
}) {
  const { t } = useTranslation()
  const filters = similarFilters(difficulty)
  const list = useQuery({
    // One more than shown: the chart itself is among them.
    ...chartQueries.list({ q: '', page: 1, pageSize: shown + 1, order: 'hot', ...filters }),
    enabled: !!filters,
    placeholderData: undefined,
  })
  const charts = list.data?.items
    .filter((other) => other.id !== chart.id && supportsChart(other))
    .slice(0, shown)
  if (!difficulty || !filters || !charts?.length) return null
  const search = new URLSearchParams({ ...filters, order: 'hot' })
  if (!filters.focus) search.delete('focus')
  return (
    <section aria-labelledby="similar-charts-heading" className={cn('space-y-3', className)}>
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <div className="flex flex-wrap items-baseline gap-x-3">
          <h2 id="similar-charts-heading" className="text-lg font-extrabold">
            {t('discovery.similar')}
          </h2>
          <p className="text-sm text-muted-foreground tabular-nums">
            {[
              blockName(difficulty),
              `${t('constants.main')} ${filters.minConstant}–${filters.maxConstant}`,
              filters.focus && t(`constants.${filters.focus}`),
            ]
              .filter(Boolean)
              .join(' · ')}
          </p>
        </div>
        <Link
          to={`/?${search}`}
          // The link is at the foot of a long page; the library is read from its top.
          onClick={() => window.scrollTo(0, 0)}
          className="inline-flex shrink-0 items-center gap-1 rounded-md text-sm font-semibold whitespace-nowrap text-link hover:underline focus-visible:ring-3 focus-visible:ring-ring"
        >
          {t('discovery.similarMore')}
          <CaretRightIcon aria-hidden="true" className="size-4" />
        </Link>
      </div>
      <div className="song-grid">
        {charts.map((other) => (
          <SiteChartCard key={other.id} chart={other} />
        ))}
      </div>
    </section>
  )
}
