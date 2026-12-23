import { useTranslation } from 'react-i18next'
import { chartText } from '@sitekit/chart-language'
import { RelativeTime } from '@sitekit/comments'
import { LevelBox } from '@sitekit/components/difficulty-badges'
import { Crown, TwoPlayerMark } from '@sitekit/components/score-marks'
import type { SourceId } from '@sitekit/source'
import type { ScoreRow } from '@players/api/types'
import { formatLocale } from '@players/i18n'
import { groupRecentPlays } from '@players/recent-plays'
import { SourceTag, sources } from './song-tile'

const isSource = (id: string): id is SourceId => sources.some((source) => source === id)

function Result({ play, locale }: { play: ScoreRow; locale: string }) {
  return (
    <>
      <Crown status={play.ClearStatus} />
      <span className="min-w-16 font-mono font-semibold text-sm text-right tabular-nums">
        {play.score.toLocaleString(locale)}
      </span>
      <span className="hidden @lg:inline w-28 font-mono text-muted-foreground text-xs text-right tabular-nums whitespace-nowrap">
        {play.good} / {play.ok} / {play.bad}
      </span>
    </>
  )
}

export function RecentPlayList({ rows, most }: { rows: ScoreRow[]; most?: number }) {
  const { t, i18n } = useTranslation()
  const locale = formatLocale(i18n.resolvedLanguage ?? 'zh-Hans')
  const date = new Intl.DateTimeFormat(locale, { dateStyle: 'short', timeStyle: 'short' })
  const groups = groupRecentPlays(rows, most)
  return (
    <>
      {groups.some((group) => group.earlier.length > 0) && (
        <p className="text-xs text-muted-foreground">
          {t('profile.overview.recentWindow', { n: rows.length })}
        </p>
      )}
      <ul className="@container divide-y" data-testid="recent-plays">
        {groups.map(({ latest: row, earlier, peak }) => {
          const title = chartText(row, i18n.resolvedLanguage).title
          const course = t(`courses.${row.course}`)
          return (
            <li key={row.source + row.id} className="min-w-0 py-2.5">
              <a
                href={row.scoreUrl}
                className="group flex items-center gap-2 @lg:gap-3 rounded-lg focus-visible:ring-2 focus-visible:ring-ring"
              >
                <LevelBox course={row.course} level={row.level} name={null} />
                <div className="flex-1 min-w-0 space-y-0.5">
                  <div
                    className="truncate font-semibold text-sm group-hover:underline"
                    title={title}
                  >
                    {title}
                  </div>
                  <div className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-muted-foreground text-xs">
                    {isSource(row.source) && <SourceTag source={row.source} />}
                    <span>
                      {course}
                      {row.side !== 'single' && ` · ${row.side.toUpperCase()}`}
                    </span>
                    <TwoPlayerMark play={row} />
                    {!row.isLatest && <span>{t('scores.oldVersion')}</span>}
                    <RelativeTime value={row.submittedAt} />
                  </div>
                </div>
                <Result play={row} locale={locale} />
              </a>
              {earlier.length > 0 && (
                <details className="mt-1 @lg:ml-[3.25rem]">
                  <summary className="w-fit cursor-pointer rounded-md py-1.5 font-medium text-primary text-xs hover:underline focus-visible:ring-2 focus-visible:ring-ring">
                    {t('profile.overview.recentGroup', {
                      n: earlier.length + 1,
                      peak: peak.toLocaleString(locale),
                    })}
                  </summary>
                  <ol className="divide-y">
                    {earlier.map((play) => (
                      <li key={play.id}>
                        <a
                          href={play.scoreUrl}
                          className="flex items-center gap-2 @lg:gap-3 py-2 rounded-md hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring"
                        >
                          <span className="flex flex-wrap flex-1 items-center gap-x-1.5 gap-y-0.5 min-w-0 text-muted-foreground text-xs">
                            <time dateTime={play.submittedAt}>
                              {date.format(new Date(play.submittedAt))}
                            </time>
                            <TwoPlayerMark play={play} />
                          </span>
                          <Result play={play} locale={locale} />
                        </a>
                      </li>
                    ))}
                  </ol>
                </details>
              )}
            </li>
          )
        })}
      </ul>
    </>
  )
}
