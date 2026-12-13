// The song source's events (GET /events): what the site holds for a time and players take part
// in. A charting event is entered with a new chart, chosen on the upload page or as a draft is
// published (chart-status.tsx); it may ask something of whoever enters, and the page shows
// whether the viewer meets it. The server says what is met and judges the entry again: nothing
// here decides it.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowSquareOutIcon,
  ArrowsClockwiseIcon,
  CheckCircleIcon,
  ConfettiIcon,
  XCircleIcon,
} from '@phosphor-icons/react'
import { api } from './api/client'
import { endpoints } from './api/endpoints'
import type { EventRequirement, SiteEvent } from './api/types'
import { Button } from './components/ui/button'
import { ToggleRow } from './components/toggle-row'
import { formatLocale } from './i18n'
import { cn } from './lib/utils'
import { SOURCE } from './source'

const eventsKey = () => [SOURCE, 'events'] as const

/**
 * The source's events, the newest first, past ones too. What the viewer meets changes when they
 * bind an account at the account center, in another tab: the list is read again whenever the
 * page is come back to, and `recheck` reads it at once.
 */
export function useEvents() {
  // The address is taken when the query is made, as every source-bound one is.
  const address = endpoints.events
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: eventsKey(),
    queryFn: ({ signal }) =>
      api<{ items: SiteEvent[] }>(address, { signal }).then((page) => page.items),
    staleTime: 0,
  })
  return {
    events: data ?? null,
    error: data ? '' : (error?.message ?? ''),
    checking: isFetching,
    recheck: () => void refetch(),
  }
}

/** Whether the viewer has entered all the charts the event takes of them: one, when it says so. */
export const entryUsed = (event: SiteEvent) => event.singleEntry && event.entered

/** Why a chart cannot be entered in the event now, '' when it can. */
export function entryBlock(
  event: SiteEvent | undefined,
): '' | 'closed' | 'entered' | 'requirements' {
  if (!event) return ''
  if (!event.open) return 'closed'
  if (entryUsed(event)) return 'entered'
  return event.eligible ? '' : 'requirements'
}

/** What a requirement of an event asks, in words. */
export function useRequirementText() {
  const { t } = useTranslation()
  return (requirement: EventRequirement) =>
    requirement.kind === 'bilibili_account'
      ? t('events.requirements.bilibili_account')
      : t('events.requirements.unknown')
}

/** The page of an event, which belongs to no source. */
export const eventPage = (id: string) => `/events/${encodeURIComponent(id)}`

/** Where an event is in its time: not begun, taking charts, or over. */
export function eventPhase(event: SiteEvent, now = Date.now()): 'upcoming' | 'open' | 'ended' {
  if (event.open) return 'open'
  return event.startsAt && new Date(event.startsAt).getTime() > now ? 'upcoming' : 'ended'
}

/** The phase of an event as a small mark. */
export function EventPhase({ event }: { event: SiteEvent }) {
  const { t } = useTranslation()
  const phase = eventPhase(event)
  return (
    <span
      data-phase={phase}
      className={cn(
        'inline-flex h-[1.375rem] shrink-0 items-center rounded-[7px] px-2 text-xs font-semibold',
        phase === 'open' ? 'bg-primary text-primary-foreground' : 'bg-muted text-muted-foreground',
      )}
    >
      {t(`events.phases.${phase}`)}
    </span>
  )
}

/** When the event takes charts, '' when it says neither a start nor an end. */
export function useEventPeriod() {
  const { t, i18n } = useTranslation()
  return (event: SiteEvent) => {
    const day = (value: string) =>
      new Date(value).toLocaleString(formatLocale(i18n.language), {
        dateStyle: 'medium',
        timeStyle: 'short',
      })
    if (event.startsAt && event.endsAt)
      return t('events.period', { start: day(event.startsAt), end: day(event.endsAt) })
    if (event.endsAt) return t('events.until', { end: day(event.endsAt) })
    if (event.startsAt) return t('events.from', { start: day(event.startsAt) })
    return ''
  }
}

/**
 * What the event asks, each with whether the viewer meets it; one that is not met says where to
 * put it right. Without `judged` (a visitor, whom the server cannot judge) it only lists them.
 */
export function EventRequirements({
  event,
  checking,
  onRecheck,
  judged = true,
}: {
  event: SiteEvent
  checking: boolean
  onRecheck: () => void
  judged?: boolean
}) {
  const { t } = useTranslation()
  const text = useRequirementText()
  if (!event.requirements.length) return null
  if (!judged)
    return (
      <div className="flex flex-col gap-2" data-testid="event-requirements">
        <h3 className="text-sm font-bold">{t('events.requirementsHeading')}</h3>
        <ul className="flex list-disc flex-col gap-1 pl-5 text-sm">
          {event.requirements.map((requirement) => (
            <li key={requirement.kind}>{text(requirement)}</li>
          ))}
        </ul>
      </div>
    )
  return (
    <div className="flex flex-col gap-2" data-testid="event-requirements">
      <h3 className="text-sm font-bold">{t('events.requirementsHeading')}</h3>
      <ul className="flex flex-col gap-2">
        {event.requirements.map((requirement) => (
          <li
            key={requirement.kind}
            data-met={requirement.met}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm"
          >
            <span
              className={cn(
                'inline-flex items-center gap-1.5',
                requirement.met ? 'text-foreground' : 'text-destructive',
              )}
            >
              {requirement.met ? (
                <CheckCircleIcon aria-hidden="true" weight="fill" className="size-4 shrink-0" />
              ) : (
                <XCircleIcon aria-hidden="true" weight="fill" className="size-4 shrink-0" />
              )}
              {text(requirement)}
              <span className="sr-only">
                {requirement.met ? t('events.requirementMet') : t('events.requirementUnmet')}
              </span>
            </span>
            {!requirement.met && requirement.kind === 'bilibili_account' && (
              <a
                className="inline-flex items-center gap-1 font-semibold text-primary underline-offset-4 hover:underline"
                href={endpoints.accountConnections}
                target="_blank"
                rel="noreferrer"
              >
                {t('events.bindBilibili')}
                <ArrowSquareOutIcon aria-hidden="true" className="size-3.5" />
              </a>
            )}
          </li>
        ))}
      </ul>
      {!event.eligible && (
        <div>
          <Button type="button" variant="outline" size="sm" disabled={checking} onClick={onRecheck}>
            <ArrowsClockwiseIcon aria-hidden="true" className={cn(checking && 'animate-spin')} />
            {checking ? t('events.rechecking') : t('events.recheck')}
          </Button>
        </div>
      )}
    </div>
  )
}

/**
 * That the event takes one chart of each uploader, and whether the viewer's is in already;
 * nothing for an event that takes any number.
 */
export function EventEntryLimit({ event }: { event: SiteEvent }) {
  const { t } = useTranslation()
  if (!event.singleEntry) return null
  return (
    <p
      className={cn('text-sm', event.entered && 'text-destructive')}
      data-testid="event-entry-limit"
      data-used={entryUsed(event)}
    >
      {t(event.entered ? 'events.singleEntryUsed' : 'events.singleEntry')}
    </p>
  )
}

/**
 * The choice of an event for a chart about to be published, on the upload page and in the dialog
 * that publishes a draft: none, or one of those open now. The chosen one shows what it asks.
 */
export function EventPicker({
  value,
  disabled,
  onChange,
}: {
  /** The chosen event's id, '' for none. */
  value: string
  disabled: boolean
  onChange: (id: string) => void
}) {
  const { t } = useTranslation()
  const { events, error, checking, recheck } = useEvents()
  const period = useEventPeriod()
  const open = events?.filter((event) => event.open || event.id === value) ?? []
  const chosen = open.find((event) => event.id === value)
  return (
    <div className="flex flex-col gap-4">
      <div>
        <h2 className="text-base font-extrabold">{t('events.enter')}</h2>
        <p className="mt-1 text-sm text-muted-foreground">{t('events.enterDescription')}</p>
      </div>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      {events && !open.length && (
        <p className="text-sm text-muted-foreground">{t('events.noneOpen')}</p>
      )}
      {open.length > 0 && (
        <div className="flex flex-col gap-2" role="group" aria-label={t('events.enter')}>
          {open.map((event) => (
            <ToggleRow
              key={event.id}
              title={event.name}
              detail={period(event) || t('events.kinds.charting')}
              pressed={event.id === value}
              pressedLabel={t('events.entering')}
              idleLabel={t('events.notEntering')}
              disabled={disabled}
              onToggle={() => onChange(event.id === value ? '' : event.id)}
            />
          ))}
        </div>
      )}
      {chosen && !chosen.open && (
        <p role="alert" className="text-sm text-destructive">
          {t('events.closed')}
        </p>
      )}
      {chosen && <EventEntryLimit event={chosen} />}
      {chosen && <EventRequirements event={chosen} checking={checking} onRecheck={recheck} />}
    </div>
  )
}

/** The event a chart was entered in, as a link to the event's page. */
export function EventBadge({ id }: { id: string }) {
  const { t } = useTranslation()
  const { events } = useEvents()
  const event = events?.find((item) => item.id === id)
  // An event is named by the list alone: nothing is shown until it is read.
  if (!event) return null
  return (
    <a
      href={eventPage(id)}
      title={t('events.entered', { name: event.name })}
      className="inline-flex h-[1.375rem] items-center gap-1.5 rounded-[7px] border px-2 text-xs font-semibold hover:bg-muted"
      data-testid="chart-event"
    >
      <ConfettiIcon aria-hidden="true" className="size-3.5 shrink-0 opacity-70" />
      {event.name}
    </a>
  )
}
