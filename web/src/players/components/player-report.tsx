import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { ImageIcon } from '@phosphor-icons/react'
import { chartText } from '@sitekit/chart-language'
import { saveBlob } from '@sitekit/chart-package'
import { LevelBox } from '@sitekit/components/difficulty-badges'
import { Crown } from '@sitekit/components/score-marks'
import { Button } from '@sitekit/components/ui/button'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { cn } from '@sitekit/lib/utils'
import { useNotification } from '@sitekit/notification-context'
import { cardImage } from '@sitekit/score-card'
import type { SourceId } from '@sitekit/source'
import { formatLocale } from '@players/i18n'
import { playerQueries } from '@players/queries'
import { drawReportCard, reportPeriods, type ReportChoice } from '@players/report'
import { SourceTag, songPage, sources } from './song-tile'

const choices: ReportChoice[] = ['thisMonth', 'lastMonth', 'thisYear', 'lastYear']
const isSource = (id: string): id is SourceId => sources.some((source) => source === id)

/**
 * A player's month or year on both sources (GET /users/{id}/report): how much they played,
 * on how many days, the crowns of the period and the charts played most, with the whole as a
 * picture to keep. The periods are calendar months and years in UTC.
 */
export function PlayerReportPanel({ id, nickname }: { id: string; nickname: string }) {
  const { t, i18n } = useTranslation()
  const { notify } = useNotification()
  const [choice, setChoice] = useState<ReportChoice>('thisMonth')
  const [drawing, setDrawing] = useState(false)
  const period = reportPeriods(new Date())[choice]
  const answer = useQuery(playerQueries.report(id, period))
  const report = answer.data
  const locale = formatLocale(i18n.resolvedLanguage ?? 'zh-Hans')
  const number = (value: number) => value.toLocaleString(locale)
  const [year, month] = period.split('-')
  const periodName = month
    ? t('profile.overview.report.month', { year, month: Number(month) })
    : t('profile.overview.report.year', { year })
  const numbers: [string, number][] = report
    ? [
        [t('profile.overview.report.plays'), report.plays],
        [t('profile.overview.report.days'), report.days],
        [t('profile.overview.report.blocks'), report.blocks],
        [t('profile.overview.stats.fullCombo'), report.fullCombo],
        [t('profile.overview.stats.allGood'), report.allGood],
      ]
    : []
  const blockName = (block: NonNullable<typeof report>['top'][number]) =>
    `${chartText(block, i18n.resolvedLanguage).title} · ${t(`courses.${block.course}`)} ★${block.level}`
  const save = () => {
    if (!report) return
    setDrawing(true)
    cardImage((canvas) =>
      drawReportCard(canvas, {
        heading: t('profile.overview.report.heading', { name: nickname, period: periodName }),
        numbers: numbers.map(([label, value]) => [label, number(value)]),
        topLabel: t('profile.overview.report.top'),
        top: report.top.map((block) => ({
          name: blockName(block),
          detail: `${t('profile.overview.report.times', { n: block.plays })} · ${number(block.best)}`,
        })),
        site: location.host,
      }),
    )
      .then((image) => saveBlob(image, `${nickname} ${period}.png`.replace(/[\\/:*?"<>|]/g, '_')))
      .catch(() => notify(t('profile.overview.report.failed'), 'error'))
      .finally(() => setDrawing(false))
  }
  return (
    <section
      aria-labelledby="player-report-heading"
      data-testid="player-report"
      className="@container space-y-4 bg-card shadow-elev-1 p-6 rounded-[28px] min-w-0"
    >
      <div className="flex flex-wrap justify-between items-center gap-x-4 gap-y-2">
        <h2 id="player-report-heading" className="font-extrabold text-xl tracking-tight">
          {t('profile.overview.report.title')}
          <span className="ml-2 font-semibold text-muted-foreground text-sm">{periodName}</span>
        </h2>
        <div
          role="radiogroup"
          aria-label={t('profile.overview.report.title')}
          className="flex gap-1 bg-muted p-1 rounded-full"
        >
          {choices.map((name) => (
            <button
              key={name}
              type="button"
              role="radio"
              aria-checked={choice === name}
              onClick={() => setChoice(name)}
              className={cn(
                'px-3 rounded-full outline-none focus-visible:ring-3 focus-visible:ring-ring h-8 font-semibold text-sm whitespace-nowrap',
                choice === name ? 'bg-card shadow-elev-1' : 'text-muted-foreground',
              )}
            >
              {t(`profile.overview.report.${name}`)}
            </button>
          ))}
        </div>
      </div>
      {!report ? (
        answer.isError ? (
          <p className="py-4 text-muted-foreground text-sm text-center">{answer.error.message}</p>
        ) : (
          <Skeleton className="rounded-[14px] w-full h-24" />
        )
      ) : report.plays === 0 ? (
        <p className="py-6 text-muted-foreground text-sm text-center">
          {t('profile.overview.report.none')}
        </p>
      ) : (
        <>
          <dl className="gap-3 grid grid-cols-2 @md:grid-cols-3 @2xl:grid-cols-5">
            {numbers.map(([label, value]) => (
              <div key={label} className="bg-muted p-3 rounded-[16px] min-w-0">
                <dt className="font-bold text-muted-foreground text-xs truncate">{label}</dt>
                <dd className="mt-1 font-extrabold text-2xl leading-none tabular-nums">
                  {number(value)}
                </dd>
              </div>
            ))}
          </dl>
          <div>
            <h3 className="font-bold text-muted-foreground text-xs">
              {t('profile.overview.report.top')}
            </h3>
            <ol className="divide-y">
              {report.top.map((block) => (
                <li key={`${block.source}/${block.chartId}/${block.course}/${block.side}`}>
                  <a
                    href={
                      isSource(block.source) ? songPage(block.source, block.chartId) : undefined
                    }
                    className="group flex items-center gap-3 py-2 rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring min-w-0"
                  >
                    <LevelBox course={block.course} level={block.level} name={null} />
                    <span className="flex-1 min-w-0">
                      <span className="block font-semibold text-sm truncate group-hover:underline">
                        {chartText(block, i18n.resolvedLanguage).title}
                      </span>
                      <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
                        {isSource(block.source) && <SourceTag source={block.source} />}
                        {t('profile.overview.report.times', { n: block.plays })}
                      </span>
                    </span>
                    <Crown status={block.ClearStatus} />
                    <span className="min-w-16 font-mono font-semibold text-sm text-right tabular-nums">
                      {number(block.best)}
                    </span>
                  </a>
                </li>
              ))}
            </ol>
          </div>
          <div className="flex justify-end">
            <Button variant="outline" size="sm" disabled={drawing} onClick={save}>
              <ImageIcon aria-hidden="true" />
              {t('profile.overview.report.save')}
            </Button>
          </div>
        </>
      )}
    </section>
  )
}
