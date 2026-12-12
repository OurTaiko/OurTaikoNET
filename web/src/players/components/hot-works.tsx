import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { CaretRightIcon, FireIcon } from '@phosphor-icons/react'
import { chartText } from '@sitekit/chart-language'
import { LevelChips } from '@sitekit/components/difficulty-badges'
import { SongCover } from '@sitekit/components/song-cover'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { supportsChart } from '@sitekit/courses'
import { chartQueries } from '@sitekit/queries/charts'
import { coverOf, songPage } from './song-tile'
import { recentLimit } from './recent-works'

const shown = 4

/** The server ranks by upvotes and recency. Ask for room to skip every recent slide
 * without fetching another page. Don't renumber this selection as a chart ranking. */
export function HotWorks({ recentIds }: { recentIds: string[] }) {
  const { t, i18n } = useTranslation()
  const list = useQuery(
    chartQueries.list(
      { q: '', page: 1, pageSize: recentLimit + shown, order: 'hot' },
      false,
      'fanmade',
    ),
  )
  const charts = list.data?.items
    .filter((chart) => !recentIds.includes(chart.id) && supportsChart(chart))
    .slice(0, shown)
  if (!list.isPending && !charts?.length) return null
  return (
    <section
      aria-labelledby="hot-works-heading"
      data-testid="home-hot"
      data-accent="fanmade"
      className="@container min-w-0 space-y-2 rounded-[28px] bg-card p-3 shadow-elev-1"
    >
      <div className="flex flex-wrap items-center justify-between gap-x-3 px-2">
        <h2
          id="hot-works-heading"
          className="flex items-center gap-2 text-xl font-extrabold tracking-tight"
        >
          <FireIcon weight="fill" aria-hidden="true" className="size-5 text-don" />
          {t('home.hotCharts')}
        </h2>
        <a
          href="/fanmade/?order=hot"
          className="inline-flex shrink-0 items-center gap-1 rounded-md py-2 text-sm font-semibold whitespace-nowrap text-link hover:underline focus-visible:ring-3 focus-visible:ring-ring"
        >
          {t('home.allHotCharts')}
          <CaretRightIcon aria-hidden="true" className="size-4" />
        </a>
      </div>
      <ul className="grid grid-cols-1 gap-x-2 @xl:grid-cols-2">
        {charts?.map((chart) => {
          const title = chartText(chart, i18n.resolvedLanguage).title
          const maker = chart.maker || chart.author
          return (
            <li key={chart.id} className="min-w-0">
              <a
                href={songPage('fanmade', chart.id)}
                className="group flex min-w-0 items-center gap-3 rounded-[18px] p-2 outline-none transition-colors hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring"
              >
                <SongCover
                  image={coverOf(chart)}
                  categoryIds={chart.categoryIds}
                  className="size-16 shrink-0 rounded-[12px]"
                />
                <div className="min-w-0 flex-1">
                  <h3 title={title} className="truncate text-sm font-bold">
                    {title}
                  </h3>
                  {maker && <p className="truncate text-xs text-muted-foreground">{maker}</p>}
                  <div className="mt-1">
                    <LevelChips difficulties={chart.difficulties} oneRow />
                  </div>
                </div>
              </a>
            </li>
          )
        }) ??
          Array.from({ length: shown }, (_, index) => (
            <li key={index} className="p-2">
              <Skeleton className="h-16 rounded-[12px]" />
            </li>
          ))}
      </ul>
    </section>
  )
}
