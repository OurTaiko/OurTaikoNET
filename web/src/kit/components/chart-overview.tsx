import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ClockIcon, FileDashedIcon, GameControllerIcon, MetronomeIcon } from '@phosphor-icons/react'
import type { ManagedChart } from '../chart-manage'
import { chartText } from '../chart-language'
import { chartOwners } from '../chart-owners'
import { ChartStatusBadge } from '../chart-status'
import { CategoryLabels } from '../categories'
import { EventBadge } from '../events'
import { formatLocale } from '../i18n'
import { cn } from '../lib/utils'
import { useSite } from '../site'
import { SOURCE } from '../source'
import { ChartTags } from '../tags'
import { ChartAudioPlayer } from './audio-player'
import { ChartCover } from './chart-cover'
import { ChartVersions } from './chart-versions'
import { PlayerLink } from './player-link'
import { formatBpm, formatDuration } from './song-cover'
import { SourceTag } from './source-tag'
import { UserAvatar } from './user-avatar'

const card = 'min-w-0 rounded-[24px] bg-card p-4 shadow-elev-1 sm:p-5'

/** The sleeve and title stay together. The player moves below them when space runs out. */
export function ChartHeader({
  chart,
  canManage,
  children,
}: {
  chart: ManagedChart
  canManage: boolean
  children: ReactNode
}) {
  const { t, i18n } = useTranslation()
  const text = chartText(chart, i18n.resolvedLanguage)
  const bpm = formatBpm(chart.bpm)
  const hasFiles = chart.hasFiles !== false
  const published = chart.status === 'published'
  return (
    <header
      className={cn(
        card,
        'grid grid-cols-[clamp(4.75rem,25%,6.5rem)_minmax(0,1fr)] items-center gap-x-3 gap-y-3 @min-[40rem]/detail:grid-cols-[11rem_minmax(0,1fr)] @min-[40rem]/detail:gap-x-6 @min-[58rem]/detail:grid-cols-[clamp(11rem,19%,13rem)_minmax(0,1fr)_minmax(23rem,36%)]',
      )}
    >
      <ChartCover chart={chart} className="w-full @min-[40rem]/detail:row-span-2" />
      <div className="min-w-0 space-y-1.5">
        <div className="flex flex-wrap items-center gap-1.5 wrap-anywhere [&>a]:h-auto [&>a]:min-h-[1.375rem] [&_li]:min-w-0 [&_li>span]:h-auto [&_li>span]:max-w-full [&_li>span]:whitespace-normal">
          <SourceTag source={SOURCE} />
          <CategoryLabels ids={chart.categoryIds} />
          {chart.eventId && <EventBadge id={chart.eventId} />}
          <ChartStatusBadge status={chart.status} />
        </div>
        <h1
          id="chart-title"
          className="text-[clamp(1.5rem,3.2cqw,2.25rem)] leading-[1.15] font-extrabold tracking-tight text-balance wrap-anywhere"
        >
          {text.title}
        </h1>
        {text.subtitle && (
          <p className="text-sm text-muted-foreground wrap-anywhere sm:text-base">
            {text.subtitle}
          </p>
        )}
        {chart.title !== text.title && (
          <p className="text-sm text-muted-foreground wrap-anywhere">{chart.title}</p>
        )}
        {published && <ChartTags chart={chart} />}
        {(bpm || hasFiles) && (
          <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 pt-1 text-xs font-semibold text-muted-foreground tabular-nums sm:text-sm [&>li]:inline-flex [&>li]:items-center [&>li]:gap-1.5 [&_svg]:size-4">
            {bpm && (
              <li>
                <MetronomeIcon aria-hidden="true" />
                {bpm} BPM
              </li>
            )}
            {hasFiles && (
              <li>
                <ClockIcon aria-hidden="true" />
                <span className="sr-only">{t('messages.duration')} </span>
                {formatDuration(chart.duration)}
              </li>
            )}
            {hasFiles && published && (
              <li>
                <GameControllerIcon aria-hidden="true" />
                {t('interactions.playCount', { count: chart.playCount })}
              </li>
            )}
          </ul>
        )}
      </div>
      <div className="col-span-full min-w-0 @min-[40rem]/detail:col-span-1">
        {hasFiles ? (
          <ChartAudioPlayer
            compact
            className="rounded-[16px] border-0 bg-muted"
            label={t('messages.audioPreview')}
            chartId={chart.id}
            version={chart.audioHash}
            startAt={chart.demoStart}
            knownDuration={chart.duration}
          />
        ) : (
          <p
            role="status"
            className="flex items-center gap-2 rounded-[16px] bg-muted p-4 text-sm text-muted-foreground"
          >
            <FileDashedIcon className="size-5 shrink-0" aria-hidden="true" />
            {t(canManage ? 'messages.noFilesManagerText' : 'messages.noFilesText')}
          </p>
        )}
      </div>
      <div className="col-span-full flex min-w-0 flex-wrap items-center justify-between gap-2 @min-[58rem]/detail:col-start-2">
        {children}
      </div>
    </header>
  )
}

/** Only source-specific IDs, ownership and history remain below the difficulty controls. */
export function ChartInformation({
  chart,
  className,
}: {
  chart: ManagedChart
  className?: string
}) {
  const { t, i18n } = useTranslation()
  const { chartRecord } = useSite()
  const owners = chartOwners(chart)
  const date = (value: string) =>
    new Date(value).toLocaleString(formatLocale(i18n.resolvedLanguage), {
      dateStyle: 'medium',
      timeStyle: 'short',
    })
  return (
    <section
      aria-labelledby="chart-information-heading"
      className={cn(card, '@container', className)}
    >
      <h2 id="chart-information-heading" className="text-lg font-extrabold">
        {t('messages.chartInformation')}
      </h2>
      <dl
        className={cn(
          'mt-3 grid gap-x-4 gap-y-3 text-sm tabular-nums @md:grid-cols-[repeat(auto-fit,minmax(10rem,1fr))]',
          '[&>div]:flex [&>div]:min-w-0 [&>div]:justify-between [&>div]:gap-x-3 @md:[&>div]:flex-col @md:[&>div]:justify-start @md:[&>div]:gap-y-1',
          '[&_dt]:shrink-0 [&_dt]:text-muted-foreground @md:[&_dt]:text-xs',
          '[&_dd]:text-right [&_dd]:font-semibold [&_dd]:wrap-anywhere @md:[&_dd]:text-left',
        )}
      >
        <div>
          <dt>{t('messages.chartNumber')}</dt>
          <dd>#{chart.numberId}</dd>
        </div>
        {chartRecord?.(chart)}
        {chart.scenePreset && (
          <div>
            <dt>{t('messages.scenePreset')}</dt>
            <dd>{chart.scenePreset}</dd>
          </div>
        )}
        {owners.length > 0 && (
          <div>
            <dt>{t('collaboration.owners')}</dt>
            <dd className="flex flex-wrap justify-end gap-2 @md:justify-start">
              {owners.map((owner) => (
                <PlayerLink
                  key={owner.id}
                  className="inline-flex max-w-full items-center gap-2 text-link hover:underline"
                  id={owner.id}
                >
                  <UserAvatar
                    nickname={owner.nickname}
                    avatarPath={owner.avatarPath}
                    className="size-5"
                    fallbackClassName="text-xs"
                  />
                  <span className="min-w-0 wrap-anywhere">{owner.nickname}</span>
                </PlayerLink>
              ))}
            </dd>
          </div>
        )}
        <div>
          <dt>{t('messages.createdAt')}</dt>
          <dd>
            <time dateTime={chart.createdAt}>{date(chart.createdAt)}</time>
          </dd>
        </div>
        <div>
          <dt>{t('messages.lastChanged')}</dt>
          <dd>
            <time dateTime={chart.updateAt}>{date(chart.updateAt)}</time>
          </dd>
        </div>
      </dl>
      <ChartVersions id={chart.id} />
    </section>
  )
}

export function ChartNotes({
  description,
  className,
}: {
  description: string
  className?: string
}) {
  const { t } = useTranslation()
  return (
    <section aria-labelledby="chart-notes-heading" className={cn(card, className)}>
      <h2 id="chart-notes-heading" className="text-lg font-extrabold">
        {t('messages.notes')}
      </h2>
      <p className="mt-3 whitespace-pre-wrap text-sm leading-7 text-muted-foreground wrap-anywhere">
        {description}
      </p>
    </section>
  )
}
