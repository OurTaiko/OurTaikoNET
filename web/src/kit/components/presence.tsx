// A player's presence on a page: the dot on their avatar, and the line that says what they are
// doing. Both show nothing of a player who is away and of one the viewer may not see the
// presence of; the server does not tell those apart (../queries/presence).
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { cn } from 'cn'
import { chartText } from '../chart-language'
import { RelativeTime } from '../comments'
import { courseNames, type BaseCourse } from '../courses'
import { presenceQueries, type Presence } from '../queries/presence'
import { danAddress } from '../search/catalogs'

/** The presence of a player, once known; of nobody (no id), nothing is asked. */
export function usePresence(userId: string | undefined) {
  return useQuery({ ...presenceQueries.of(userId ?? ''), enabled: !!userId }).data
}

/** What an online player is at, in a word: the game before the website. */
function useWhere() {
  const { t } = useTranslation()
  return (presence: Presence) =>
    presence.client === 'game' ? t('presence.inGame') : t('presence.onWebsite')
}

/**
 * Something that pictures a player (their avatar), with a dot at its corner while they are
 * online.
 */
export function WithPresence({
  userId,
  className,
  children,
}: {
  userId: string | undefined
  className?: string
  children: ReactNode
}) {
  const presence = usePresence(userId)
  const where = useWhere()
  return (
    <span className={cn('relative inline-flex shrink-0', className)}>
      {children}
      {presence?.online && (
        <span
          role="img"
          data-testid="presence-dot"
          data-client={presence.client}
          aria-label={where(presence)}
          title={where(presence)}
          className="absolute right-[3%] bottom-[3%] size-[28%] min-h-2.5 min-w-2.5 max-h-4 max-w-4 rounded-full bg-emerald-500 ring-2 ring-card"
        />
      )}
    </span>
  )
}

const link =
  'rounded-sm underline-offset-2 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/40'

/** The chart a presence names, by its title and linked to its page; nothing while unknown. */
function ChartName({ presence, linked }: { presence: Presence; linked: boolean }) {
  const { i18n } = useTranslation()
  const { source, chartId } = presence
  const chart = useQuery({
    ...presenceQueries.chart(source ?? 'fanmade', chartId ?? ''),
    enabled: !!source && !!chartId,
  }).data
  if (!chart || !source || !chartId) return null
  const course = presence.course ? courseNames[presence.course as BaseCourse] : ''
  const title = chartText(chart, i18n.resolvedLanguage).title
  return (
    <>
      {linked ? (
        // A page of a source: a plain link, which the root follows in place from any area.
        <a
          href={`/${source}/charts/${chartId}`}
          className={cn(link, 'font-medium text-foreground')}
        >
          {title}
        </a>
      ) : (
        <span className="font-medium text-foreground">{title}</span>
      )}
      {course && ` ${course}`}
    </>
  )
}

/** What an online player is doing, after where they are. */
function Doing({ presence, linked }: { presence: Presence; linked: boolean }) {
  const { t } = useTranslation()
  const { activity, source, chartId, danId, mode } = presence
  const named = !!source && !!chartId
  switch (activity) {
    case 'playing':
    case 'result': {
      const what =
        activity === 'result'
          ? t('presence.activity.result')
          : // A chart of the player's own disk is never named.
            named
            ? t('presence.activity.playing')
            : t('presence.activity.playingLocal')
      return (
        <>
          {what}
          {named && (
            <>
              {' '}
              <ChartName presence={presence} linked={linked} />
            </>
          )}
          {mode && mode !== 'single' && ` · ${t(`presence.mode.${mode}`)}`}
        </>
      )
    }
    case 'viewing_chart':
      return (
        <>
          {t('presence.activity.viewing_chart')}
          {named && (
            <>
              {' '}
              <ChartName presence={presence} linked={linked} />
            </>
          )}
        </>
      )
    case 'dan':
      return linked && danId ? (
        <a href={danAddress(danId)} className={link}>
          {t('presence.activity.dan')}
        </a>
      ) : (
        t('presence.activity.dan')
      )
    case 'menu':
    case 'song_select':
    case 'battle':
    case 'story':
    case 'multi_room':
    case 'remote_room':
    case 'world_lobby':
    case 'editing':
      return t(`presence.activity.${activity}`)
    default:
      // At the website and no more (browsing), or something a newer server names.
      return null
  }
}

/**
 * A line on a player's presence: where they are and what they are doing, or when they were
 * last seen. Nothing for a player never seen, or whose presence is not the viewer's to see.
 * `plain` leaves out the links to what they are at, for a line that is itself inside a link.
 */
export function PresenceLine({
  userId,
  plain = false,
  className,
}: {
  userId: string
  plain?: boolean
  className?: string
}) {
  const { t } = useTranslation()
  const presence = usePresence(userId)
  const where = useWhere()
  if (!presence) return null
  if (!presence.online) {
    if (!presence.lastSeenAt) return null
    return (
      <p data-testid="presence-line" className={cn('text-sm text-muted-foreground', className)}>
        {t('presence.lastSeen')} <RelativeTime value={presence.lastSeenAt} />
      </p>
    )
  }
  const doing = <Doing presence={presence} linked={!plain} />
  return (
    <p
      data-testid="presence-line"
      data-client={presence.client}
      className={cn('flex min-w-0 items-center gap-1.5 text-sm text-muted-foreground', className)}
    >
      <span aria-hidden="true" className="size-2 shrink-0 rounded-full bg-emerald-500" />
      <span className="min-w-0 truncate">
        <span className="font-medium text-emerald-700 dark:text-emerald-400">
          {where(presence)}
        </span>
        {/* Nothing follows where there is no more to say. */}
        <span className="before:content-['_·_'] empty:hidden">{doing}</span>
      </span>
    </p>
  )
}
