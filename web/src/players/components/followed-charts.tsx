import { useQueries } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { chartQueries } from '@sitekit/queries/charts'
import { newestOf } from '@players/newest'
import { useSession } from '@players/session'
import { SongTile, sources } from './song-tile'

const shown = 6

/**
 * The newest charts of the players the signed-in player follows, of both sources together (the
 * chart list's `following` filter). Nothing for a visitor, or while they follow nobody who has
 * published: the home page is whole without it.
 */
export function FollowedCharts() {
  const { t } = useTranslation()
  const { user } = useSession()
  const lists = useQueries({
    queries: sources.map((source) => ({
      ...chartQueries.list({ q: '', page: 1, pageSize: shown, following: 'yes' }, false, source),
      enabled: !!user,
      placeholderData: undefined,
      retry: false,
    })),
  })
  if (!user) return null
  const charts = newestOf(
    sources.map((source, index) =>
      (lists[index].data?.items ?? []).map((chart) => ({ source, chart })),
    ),
    shown,
    (work) => work.chart.createdAt,
  )
  if (!charts.length) return null
  return (
    <section
      aria-labelledby="followed-charts-heading"
      data-testid="home-followed"
      className="min-w-0 space-y-3 rounded-[28px] bg-card px-5 py-4 shadow-elev-1"
    >
      <h2 id="followed-charts-heading" className="text-xl font-extrabold tracking-tight">
        {t('follow.feed')}
      </h2>
      <div className="song-grid">
        {charts.map(({ source, chart }) => (
          <SongTile key={`${source}/${chart.id}`} source={source} chart={chart} />
        ))}
      </div>
    </section>
  )
}
