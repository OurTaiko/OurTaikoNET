import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Crown } from '@sitekit/components/score-marks'
import type { PlayerStats } from '@players/api/types'
import { formatLocale } from '@players/i18n'
import { playerQueries } from '@players/queries'

/** The plays of each of the last days as bars from one baseline; a day's count is its tooltip. */
function Trend({ days, locale }: { days: PlayerStats['days']; locale: string }) {
  const { t } = useTranslation()
  const most = Math.max(1, ...days.map((day) => day.plays))
  const date = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric', timeZone: 'UTC' })
  // Each day a 6 wide bar with a 2 gap, on a 40 high plot.
  const step = 8,
    height = 40
  const total = days.reduce((sum, day) => sum + day.plays, 0)
  return (
    <div className="min-w-0">
      <div className="flex items-baseline justify-between gap-3 text-xs">
        <h3 className="font-bold text-muted-foreground">{t('profile.overview.stats.trend')}</h3>
        <span className="tabular-nums text-muted-foreground">
          {t('profile.overview.stats.trendTotal', { n: total })}
        </span>
      </div>
      <svg
        viewBox={`0 0 ${days.length * step - 2} ${height}`}
        preserveAspectRatio="none"
        role="img"
        aria-label={`${t('profile.overview.stats.trend')}: ${t('profile.overview.stats.trendTotal', { n: total })}`}
        className="mt-2 h-12 w-full"
      >
        {days.map((day, index) => {
          // A day with plays is never drawn flat.
          const bar = day.plays ? Math.max(3, (day.plays / most) * height) : 1
          return (
            <g key={day.date}>
              <title>
                {t('profile.overview.stats.day', {
                  date: date.format(new Date(day.date)),
                  n: day.plays,
                })}
              </title>
              {/* The whole column answers the pointer, not only the bar. */}
              <rect x={index * step - 1} width={step} height={height} fill="transparent" />
              <rect
                x={index * step}
                y={height - bar}
                width={step - 2}
                height={bar}
                rx={day.plays ? 1.5 : 0}
                className={day.plays ? 'fill-primary' : 'fill-border'}
              />
            </g>
          )
        })}
      </svg>
      <div className="mt-1 flex justify-between text-[0.6875rem] text-muted-foreground tabular-nums">
        <span>{date.format(new Date(days[0].date))}</span>
        <span>{date.format(new Date(days[days.length - 1].date))}</span>
      </div>
    </div>
  )
}

/**
 * A player's plays summed up over both sources (GET /users/{id}/stats): the blocks they played
 * by the best crown, the plays of the last 30 days, and the same crowns for each star level.
 * Left out for a player without a play, and when the numbers cannot be read: the page is
 * whole without it.
 */
export function PlayerStatsPanel({ id }: { id: string }) {
  const { t, i18n } = useTranslation()
  const stats = useQuery(playerQueries.stats(id)).data
  if (!stats || !stats.blocks) return null
  const locale = formatLocale(i18n.resolvedLanguage ?? 'zh-Hans')
  const number = (value: number) => value.toLocaleString(locale)
  const tiles = [
    { key: 'blocks', value: stats.blocks, crown: 0 },
    { key: 'cleared', value: stats.cleared, crown: 1 },
    { key: 'fullCombo', value: stats.fullCombo, crown: 2 },
    { key: 'allGood', value: stats.allGood, crown: 3 },
  ] as const
  const widest = Math.max(...stats.levels.map((level) => level.blocks))
  return (
    <section
      aria-labelledby="player-stats-heading"
      data-testid="player-stats"
      className="@container space-y-5 bg-card shadow-elev-1 p-6 rounded-[28px] min-w-0"
    >
      <h2 id="player-stats-heading" className="font-extrabold text-xl tracking-tight">
        {t('profile.overview.stats.title')}
      </h2>
      <dl className="grid grid-cols-2 @lg:grid-cols-4 gap-3">
        {tiles.map((tile) => (
          <div key={tile.key} className="bg-muted p-3 rounded-[16px] min-w-0">
            <dt className="flex items-center gap-1.5 font-bold text-muted-foreground text-xs">
              {tile.crown > 0 && <Crown status={tile.crown} className="size-4" />}
              <span className="truncate">{t(`profile.overview.stats.${tile.key}`)}</span>
            </dt>
            <dd className="mt-1 font-extrabold text-2xl leading-none tabular-nums">
              {number(tile.value)}
            </dd>
          </div>
        ))}
      </dl>
      {stats.days.length > 0 && <Trend days={stats.days} locale={locale} />}
      <div>
        <h3 className="font-bold text-muted-foreground text-xs">
          {t('profile.overview.stats.levels')}
        </h3>
        <ul className="space-y-1.5 mt-2">
          {stats.levels.map((level) => (
            <li key={level.level} className="flex items-center gap-3 text-sm">
              <span className="w-9 font-bold tabular-nums shrink-0">
                {t('profile.overview.stats.level', { n: level.level })}
              </span>
              <span className="flex-1 bg-muted rounded-full h-2 min-w-0 overflow-hidden">
                <span
                  className="block bg-primary rounded-full h-full"
                  style={{ width: `${(level.blocks / widest) * 100}%` }}
                />
              </span>
              <span className="w-14 text-muted-foreground text-xs text-right tabular-nums shrink-0">
                {t('profile.overview.stats.played', { n: level.blocks })}
              </span>
              {([2, 3] as const).map((crown) => (
                <span
                  key={crown}
                  className="inline-flex items-center gap-1 w-11 text-xs tabular-nums shrink-0"
                >
                  <Crown status={crown} className="size-4" />
                  {number(crown === 2 ? level.fullCombo : level.allGood)}
                </span>
              ))}
            </li>
          ))}
        </ul>
      </div>
    </section>
  )
}
