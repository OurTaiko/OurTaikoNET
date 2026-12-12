import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ArrowRightIcon, MusicNotesIcon, UploadSimpleIcon } from '@phosphor-icons/react'
import { api } from '@players/api/client'
import { AnnouncementBody } from '@players/components/announcement-dialog'
import { SongTile, SourceTag, sourceApi } from '@players/components/song-tile'
import { eventManagerOf, useAllEvents, type SourceEvent } from '@players/events'
import { Notice } from '@players/notice'
import { useSession } from '@players/session'
import type { ChartList } from '@sitekit/api/types'
import { PageHero } from '@sitekit/components/page-hero'
import { buttonVariants } from '@sitekit/components/ui/button'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import {
  EventEntryLimit,
  EventPhase,
  EventRequirements,
  entryUsed,
  eventPage,
  eventPhase,
  useEventPeriod,
} from '@sitekit/events'
import { usePageMeta } from '@sitekit/head'
import { cn } from '@sitekit/lib/utils'

/** Whether the signed-in player holds events of some source. */
function useHoldsEvents() {
  const session = useSession()
  return Object.values(eventManagerOf).some((group) => session.user?.groups?.includes(group))
}

// 活动: everything the site holds or held, of both song sources: those taking charts first.
export function EventsPage() {
  const { t } = useTranslation()
  const { events, loading, error } = useAllEvents()
  const holds = useHoldsEvents()
  const period = useEventPeriod()
  return (
    <div className="space-y-6" data-testid="events">
      <PageHero
        title={t('events.heading')}
        actions={
          holds && (
            <Link to="/manage/events" className="font-semibold text-sm underline">
              {t('events.manage')}
            </Link>
          )
        }
      />
      {error && <Notice>{error}</Notice>}
      {loading && !events && <Skeleton className="rounded-[28px] w-full max-w-3xl h-40" />}
      {events && !events.length && (
        <p className="text-muted-foreground text-sm">{t('events.none')}</p>
      )}
      {!!events?.length && (
        <ul className="gap-3 grid xl:grid-cols-2">
          {events.map((event) => (
            <li key={event.id}>
              <Link
                to={eventPage(event.id)}
                data-testid="event-card"
                className="flex flex-col gap-2 bg-card shadow-elev-1 hover:shadow-elev-2 p-5 rounded-[28px] outline-none focus-visible:ring-3 focus-visible:ring-ring transition-shadow"
              >
                <span className="flex flex-wrap items-center gap-2">
                  <EventPhase event={event} />
                  <SourceTag source={event.source} />
                  <span className="text-muted-foreground text-xs">
                    {t(`events.kinds.${event.kind === 'charting' ? 'charting' : 'other'}`)}
                  </span>
                </span>
                <span className="font-extrabold text-lg wrap-anywhere">{event.name}</span>
                <span className="flex flex-wrap items-center gap-x-4 gap-y-1 text-muted-foreground text-sm">
                  {period(event) && <span>{period(event)}</span>}
                  <span className="flex items-center gap-1">
                    <MusicNotesIcon aria-hidden="true" className="size-4" />
                    {t('events.entryCount', { n: event.entryCount })}
                  </span>
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

// How many of an event's charts its page shows; the rest are in the source's own list.
const shownEntries = 12

/** The charts entered in an event: the newest, and the way to all of them. */
function Entries({ event }: { event: SourceEvent }) {
  const { t } = useTranslation()
  const read = useQuery({
    queryKey: [event.source, 'events', event.id, 'charts'],
    queryFn: ({ signal }) =>
      api<ChartList>(`${sourceApi(event.source)}/charts?event=${encodeURIComponent(event.id)}`, {
        signal,
      }),
  })
  const list = read.data
  return (
    <section className="space-y-3" data-testid="event-entries">
      <div className="flex flex-wrap justify-between items-baseline gap-3">
        <h2 className="font-extrabold text-lg">
          {t('events.entriesHeading', { n: list?.total ?? event.entryCount })}
        </h2>
        {!!list && list.total > shownEntries && (
          <a
            href={`/${event.source}?event=${encodeURIComponent(event.id)}`}
            className="inline-flex items-center gap-1 font-semibold text-sm underline"
          >
            {t('events.allEntries')}
            <ArrowRightIcon aria-hidden="true" className="size-3.5" />
          </a>
        )}
      </div>
      {read.error && !list && <Notice>{read.error.message}</Notice>}
      {read.isPending && <Skeleton className="rounded-[20px] w-full h-40" />}
      {list && !list.items.length && (
        <p className="text-muted-foreground text-sm">{t('events.noEntries')}</p>
      )}
      {!!list?.items.length && (
        <div className="gap-3 grid grid-cols-[repeat(auto-fill,minmax(9.5rem,1fr))]">
          {list.items.slice(0, shownEntries).map((chart) => (
            <SongTile key={chart.id} source={event.source} chart={chart} />
          ))}
        </div>
      )}
    </section>
  )
}

// One event: what it is, when it takes charts, what it asks of whoever enters and whether the
// viewer meets it, the way to enter, and the charts entered so far.
export function EventPage() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const session = useSession()
  const { events, loading, error, checking, recheck } = useAllEvents()
  const period = useEventPeriod()
  const event = events?.find((item) => item.id === id)
  usePageMeta({ title: event?.name ?? t('events.heading'), description: event?.description })
  if (error) return <Notice>{error}</Notice>
  if (loading && !event)
    return <Skeleton className="mx-auto rounded-[28px] w-full max-w-3xl h-60" />
  if (!event)
    return (
      <div className="space-y-3 mx-auto max-w-3xl">
        <Notice kind="info">{t('events.notFound')}</Notice>
        <Link to="/events" className="font-semibold text-sm underline">
          {t('events.backToAll')}
        </Link>
      </div>
    )
  const phase = eventPhase(event)
  return (
    <div className="space-y-6 mx-auto max-w-3xl" data-testid="event">
      <Link to="/events" className="font-semibold text-muted-foreground text-sm underline">
        {t('events.backToAll')}
      </Link>
      <header className="space-y-3 bg-card shadow-elev-1 p-6 rounded-[28px]">
        <div className="flex flex-wrap items-center gap-2">
          <EventPhase event={event} />
          <SourceTag source={event.source} />
          <span className="text-muted-foreground text-xs">
            {t(`events.kinds.${event.kind === 'charting' ? 'charting' : 'other'}`)}
          </span>
        </div>
        <h1 className="font-extrabold text-2xl sm:text-3xl tracking-tight wrap-anywhere">
          {event.name}
        </h1>
        <p className="text-muted-foreground text-sm">{period(event) || t('events.noPeriod')}</p>
        {event.description && <AnnouncementBody text={event.description} />}
      </header>

      <section className="space-y-4 bg-card shadow-elev-1 p-6 rounded-[28px]">
        <h2 className="font-extrabold text-lg">{t('events.howToEnter')}</h2>
        <p className="text-sm">{t('events.howToEnterCharting')}</p>
        <EventEntryLimit event={event} />
        <EventRequirements
          event={event}
          checking={checking}
          onRecheck={recheck}
          judged={!!session.user}
        />
        {!session.user && !!event.requirements.length && (
          <p className="text-muted-foreground text-sm">{t('events.signInToCheck')}</p>
        )}
        {phase === 'open' && !entryUsed(event) && (
          <a
            href={`/${event.source}/me/charts/publish?event=${encodeURIComponent(event.id)}`}
            className={cn(buttonVariants(), 'w-fit')}
            data-testid="event-enter"
          >
            <UploadSimpleIcon aria-hidden="true" />
            {t('events.enterWithChart')}
          </a>
        )}
        {phase !== 'open' && (
          <p className="text-muted-foreground text-sm" data-testid="event-not-open">
            {t(phase === 'upcoming' ? 'events.notYetOpen' : 'events.over')}
          </p>
        )}
      </section>

      <Entries event={event} />
    </div>
  )
}
