import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ArrowSquareOutIcon, DownloadSimpleIcon } from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { AnnouncementBody } from '@players/components/announcement-dialog'
import { songPage } from '@players/components/song-tile'
import {
  entriesCsv,
  eventAddress,
  eventManagerOf,
  eventsAddress,
  eventsKey,
  fromLocalInput,
  orderEvents,
  refreshEvents,
  toLocalInput,
} from '@players/events'
import { Notice } from '@players/notice'
import { useSession } from '@players/session'
import type { EventEntry, SiteEvent } from '@sitekit/api/types'
import { chartText } from '@sitekit/chart-language'
import { saveBlob } from '@sitekit/chart-package'
import { PlayerLink } from '@sitekit/components/player-link'
import { Button } from '@sitekit/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@sitekit/components/ui/card'
import { Checkbox } from '@sitekit/components/ui/checkbox'
import { Input } from '@sitekit/components/ui/input'
import { Label } from '@sitekit/components/ui/label'
import { Tabs, TabsList, TabsTrigger } from '@sitekit/components/ui/tabs'
import { Textarea } from '@sitekit/components/ui/textarea'
import { EventPhase, eventPage, useEventPeriod, useRequirementText } from '@sitekit/events'
import { formatLocale } from '@sitekit/i18n'
import { useNotification } from '@sitekit/notification-context'
import { sources, type SourceId } from '@sitekit/source'

// As the server keeps them.
const maxName = 80
const maxDescription = 4000
const idPattern = /^[a-z0-9][a-z0-9-]{0,31}$/
/** Every requirement an event can ask (the server's `requirements`). */
const requirementKinds = ['bilibili_account']

type Draft = {
  id: string
  name: string
  description: string
  startsAt: string
  endsAt: string
  requirements: string[]
  singleEntry: boolean
}
const blank: Draft = {
  id: '',
  name: '',
  description: '',
  startsAt: '',
  endsAt: '',
  requirements: [],
  singleEntry: false,
}

// 活动管理: the events of a song source, for that source's managers, who hold them: make one,
// say when it takes charts and what it asks, and see who entered with which platform account.
export function EventsAdminPage() {
  const { t } = useTranslation()
  const session = useSession()
  const managed = sources.filter((source) =>
    session.user?.groups?.includes(eventManagerOf[source.id]),
  )
  const [params, setParams] = useSearchParams()
  if (session.loading) return null
  if (managed.length === 0) return <Navigate to="/" replace />
  const source = managed.find((entry) => entry.id === params.get('source'))?.id ?? managed[0].id
  return (
    <div className="space-y-6" data-testid="events-panel">
      <header className="space-y-3">
        <div className="space-y-1">
          <h1 className="font-semibold text-2xl tracking-tight">{t('events.adminHeading')}</h1>
          <p className="text-muted-foreground text-sm">{t('events.adminIntro')}</p>
        </div>
        {managed.length > 1 && (
          <Tabs
            value={source}
            onValueChange={(value) => setParams({ source: String(value) }, { replace: true })}
          >
            <TabsList aria-label={t('events.adminSource')}>
              {managed.map((entry) => (
                <TabsTrigger key={entry.id} value={entry.id}>
                  {t(`shell.${entry.id}`)}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
        )}
      </header>
      <SourceEvents key={source} source={source} />
    </div>
  )
}

function SourceEvents({ source }: { source: SourceId }) {
  const { t } = useTranslation()
  const { confirm } = useNotification()
  const session = useSession()
  const period = useEventPeriod()
  const requirementText = useRequirementText()
  const read = useQuery({
    queryKey: eventsKey(source),
    queryFn: ({ signal }) =>
      api<{ items: SiteEvent[] }>(eventsAddress(source), { signal }).then((page) => page.items),
    staleTime: 0,
  })
  // What is being written, and which event it changes (none: a new one).
  const [draft, setDraft] = useState(blank)
  const [editing, setEditing] = useState<SiteEvent | null>(null)
  const [message, setMessage] = useState<{ kind: 'error' | 'info'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  // The event whose entries are shown.
  const [shown, setShown] = useState('')

  const write = (change: Partial<Draft>) => {
    setMessage(null)
    setDraft({ ...draft, ...change })
  }
  const start = (event: SiteEvent | null) => {
    setMessage(null)
    setEditing(event)
    setDraft(
      event
        ? {
            id: event.id,
            name: event.name,
            description: event.description,
            startsAt: toLocalInput(event.startsAt),
            endsAt: toLocalInput(event.endsAt),
            requirements: event.requirements.map((requirement) => requirement.kind),
            singleEntry: event.singleEntry,
          }
        : blank,
    )
  }
  const send = async (request: () => Promise<unknown>, done: string) => {
    setBusy(true)
    setMessage(null)
    try {
      await request()
      setMessage({ kind: 'info', text: done })
      void refreshEvents()
      return true
    } catch (e) {
      setMessage({ kind: 'error', text: (e as Error).message })
      return false
    } finally {
      setBusy(false)
    }
  }
  const startsAt = fromLocalInput(draft.startsAt)
  const endsAt = fromLocalInput(draft.endsAt)
  const backwards = !!startsAt && !!endsAt && startsAt >= endsAt
  const ready = !!draft.name.trim() && !backwards && (!!editing || idPattern.test(draft.id))
  const save = async () => {
    const said = {
      name: draft.name,
      description: draft.description,
      startsAt,
      endsAt,
      requirements: draft.requirements,
      singleEntry: draft.singleEntry,
    }
    const saved = await send(
      () =>
        editing
          ? api(eventAddress(source, editing.id), jsonRequest('PUT', said, session.csrfToken))
          : api(
              eventsAddress(source),
              jsonRequest('POST', { id: draft.id, ...said }, session.csrfToken),
            ),
      t(editing ? 'events.saved' : 'events.created'),
    )
    if (saved) start(null)
  }
  const remove = async (event: SiteEvent) => {
    const yes = await confirm({
      message: t('events.confirmDelete', { name: event.name }),
      confirmLabel: t('events.delete'),
      destructive: true,
    })
    if (!yes) return
    const removed = await send(
      () =>
        api(eventAddress(source, event.id), jsonRequest('DELETE', undefined, session.csrfToken)),
      t('events.deleted'),
    )
    if (removed && editing?.id === event.id) start(null)
  }
  const events = read.data && orderEvents(read.data.map((event) => ({ ...event, source })))
  const notice =
    message ?? (read.error && !events && { kind: 'error' as const, text: read.error.message })

  return (
    <>
      {notice && <Notice kind={notice.kind}>{notice.text}</Notice>}
      <Card className="rounded-3xl">
        <CardHeader>
          <CardTitle>{t(editing ? 'events.editHeading' : 'events.newHeading')}</CardTitle>
        </CardHeader>
        <CardContent>
          <form
            className="space-y-4"
            data-testid="event-form"
            onSubmit={(event) => {
              event.preventDefault()
              void save()
            }}
          >
            <div className="gap-4 grid sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="event-name">{t('events.name', { max: maxName })}</Label>
                <Input
                  id="event-name"
                  value={draft.name}
                  maxLength={maxName}
                  required
                  autoComplete="off"
                  disabled={busy}
                  onChange={(event) => write({ name: event.target.value })}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="event-id">{t('events.id')}</Label>
                <Input
                  id="event-id"
                  value={draft.id}
                  maxLength={32}
                  required
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="ni-xie-wo-ping-4"
                  // An event's ID is in the address of its page and never changes.
                  disabled={busy || !!editing}
                  aria-invalid={!editing && !!draft.id && !idPattern.test(draft.id)}
                  onChange={(event) => write({ id: event.target.value })}
                />
                <p className="text-muted-foreground text-xs">{t('events.idHint')}</p>
              </div>
            </div>
            <div className="gap-4 grid sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="event-starts">{t('events.startsAt')}</Label>
                <Input
                  id="event-starts"
                  type="datetime-local"
                  value={draft.startsAt}
                  disabled={busy}
                  onChange={(event) => write({ startsAt: event.target.value })}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="event-ends">{t('events.endsAt')}</Label>
                <Input
                  id="event-ends"
                  type="datetime-local"
                  value={draft.endsAt}
                  disabled={busy}
                  aria-invalid={backwards}
                  onChange={(event) => write({ endsAt: event.target.value })}
                />
              </div>
              <p className="sm:col-span-2 text-muted-foreground text-xs">
                {t(backwards ? 'events.backwards' : 'events.timesHint', {
                  zone: Intl.DateTimeFormat().resolvedOptions().timeZone,
                })}
              </p>
            </div>
            <fieldset className="space-y-2">
              <legend className="font-medium text-sm">{t('events.requirementsHeading')}</legend>
              {requirementKinds.map((kind) => (
                <div key={kind} className="flex items-center gap-3">
                  <Checkbox
                    id={`event-requires-${kind}`}
                    checked={draft.requirements.includes(kind)}
                    disabled={busy}
                    onCheckedChange={(on) =>
                      write({
                        requirements:
                          on === true
                            ? [...draft.requirements.filter((asked) => asked !== kind), kind]
                            : draft.requirements.filter((asked) => asked !== kind),
                      })
                    }
                  />
                  <Label htmlFor={`event-requires-${kind}`}>
                    {requirementText({ kind, met: false })}
                  </Label>
                </div>
              ))}
            </fieldset>
            <div className="space-y-1.5">
              <div className="flex items-center gap-3">
                <Checkbox
                  id="event-single-entry"
                  checked={draft.singleEntry}
                  disabled={busy}
                  onCheckedChange={(on) => write({ singleEntry: on === true })}
                />
                <Label htmlFor="event-single-entry">{t('events.singleEntryLabel')}</Label>
              </div>
              <p className="text-muted-foreground text-xs">{t('events.singleEntryHint')}</p>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="event-description">
                {t('events.description', { max: maxDescription })}
              </Label>
              <Textarea
                id="event-description"
                value={draft.description}
                maxLength={maxDescription}
                rows={5}
                disabled={busy}
                onChange={(event) => write({ description: event.target.value })}
              />
              {draft.description.trim() && (
                <div className="space-y-1.5 p-4 border rounded-2xl">
                  <p className="text-muted-foreground text-xs">{t('events.preview')}</p>
                  <AnnouncementBody text={draft.description} />
                </div>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-3">
              <Button type="submit" disabled={busy || !ready}>
                {t(editing ? 'events.save' : 'events.create')}
              </Button>
              {editing && (
                <Button type="button" variant="outline" disabled={busy} onClick={() => start(null)}>
                  {t('events.cancel')}
                </Button>
              )}
            </div>
          </form>
        </CardContent>
      </Card>

      <Card className="rounded-3xl">
        <CardHeader>
          <CardTitle>{t('events.listHeading', { n: events?.length ?? 0 })}</CardTitle>
        </CardHeader>
        <CardContent>
          {events && !events.length && (
            <p className="text-muted-foreground text-sm">{t('events.none')}</p>
          )}
          {!!events?.length && (
            <ul className="divide-y" data-testid="events-list">
              {events.map((event) => (
                <li key={event.id} className="space-y-3 py-3">
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                    <span className="flex flex-[1_1_14rem] flex-wrap items-center gap-2 min-w-0">
                      <EventPhase event={event} />
                      <a href={eventPage(event.id)} className="font-semibold underline truncate">
                        {event.name}
                      </a>
                      <code className="text-muted-foreground text-xs">{event.id}</code>
                    </span>
                    <span className="text-muted-foreground text-xs">
                      {period(event) || t('events.noPeriod')}
                    </span>
                    <span className="flex items-center gap-1">
                      <Button
                        variant={shown === event.id ? 'secondary' : 'outline'}
                        size="sm"
                        aria-expanded={shown === event.id}
                        onClick={() => setShown(shown === event.id ? '' : event.id)}
                      >
                        {t('events.entrants', { n: event.entryCount })}
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={busy}
                        onClick={() => start(event)}
                      >
                        {t('events.edit')}
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        className="text-destructive hover:text-destructive"
                        // One that charts were entered in stays: the server refuses too.
                        disabled={busy || event.entryCount > 0}
                        onClick={() => void remove(event)}
                      >
                        {t('events.delete')}
                      </Button>
                    </span>
                  </div>
                  {shown === event.id && <Entrants source={source} event={event} />}
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>
    </>
  )
}

/** Who entered an event with which chart and which platform account, for its holders. */
function Entrants({ source, event }: { source: SourceId; event: SiteEvent }) {
  const { t, i18n } = useTranslation()
  const read = useQuery({
    queryKey: [...eventsKey(source), event.id, 'entries'],
    queryFn: ({ signal }) =>
      api<{ items: EventEntry[] }>(`${eventAddress(source, event.id)}/entries`, { signal }).then(
        (page) => page.items,
      ),
    // The accounts are the players' own: asked for when looked at, and not kept.
    staleTime: 0,
    gcTime: 0,
  })
  const entries = read.data
  const when = (at: string) =>
    new Date(at).toLocaleString(formatLocale(i18n.language), {
      dateStyle: 'medium',
      timeStyle: 'short',
    })
  const title = (entry: EventEntry) => chartText(entry.chart, i18n.resolvedLanguage).title
  const download = () => {
    if (!entries) return
    const text = entriesCsv(
      entries.map((entry) => ({
        chart: title(entry),
        chartId: entry.chart.id,
        player: entry.player?.nickname ?? '',
        playerId: entry.player?.id ?? '',
        uid: entry.accounts.bilibili ?? '',
        at: entry.enteredAt,
      })),
    )
    // The mark at the start has spreadsheets read the file as UTF-8.
    saveBlob(new Blob(['﻿', text], { type: 'text/csv;charset=utf-8' }), `${event.id}.csv`)
  }
  if (read.error && !entries) return <Notice>{read.error.message}</Notice>
  if (!entries) return null
  if (!entries.length)
    return <p className="text-muted-foreground text-sm">{t('events.noEntries')}</p>
  return (
    <div className="space-y-2" data-testid="event-entrants">
      <div className="overflow-x-auto">
        <table className="w-full text-sm">
          <thead className="text-muted-foreground text-xs text-left">
            <tr>
              <th className="py-1.5 pr-3 font-medium">{t('events.entrantChart')}</th>
              <th className="py-1.5 pr-3 font-medium">{t('events.entrantPlayer')}</th>
              <th className="py-1.5 pr-3 font-medium">{t('events.entrantBilibili')}</th>
              <th className="py-1.5 font-medium">{t('events.entrantAt')}</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {entries.map((entry) => (
              <tr key={entry.chart.id}>
                <td className="py-1.5 pr-3">
                  <a href={songPage(source, entry.chart.id)} className="underline wrap-anywhere">
                    {title(entry)}
                  </a>
                  {entry.chart.status !== 'published' && (
                    <span className="ml-2 text-muted-foreground text-xs">
                      {t('events.entrantHidden')}
                    </span>
                  )}
                </td>
                <td className="py-1.5 pr-3">
                  {entry.player ? (
                    <PlayerLink id={entry.player.id} className="underline wrap-anywhere">
                      {entry.player.nickname}
                    </PlayerLink>
                  ) : (
                    '—'
                  )}
                </td>
                <td className="py-1.5 pr-3 tabular-nums">
                  {entry.accounts.bilibili ? (
                    <a
                      href={`https://space.bilibili.com/${encodeURIComponent(entry.accounts.bilibili)}`}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 underline"
                    >
                      {entry.accounts.bilibili}
                      <ArrowSquareOutIcon aria-hidden="true" className="size-3.5" />
                    </a>
                  ) : (
                    '—'
                  )}
                </td>
                <td className="py-1.5 text-muted-foreground whitespace-nowrap">
                  {when(entry.enteredAt)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <Button variant="outline" size="sm" onClick={download}>
        <DownloadSimpleIcon aria-hidden="true" />
        {t('events.downloadEntrants')}
      </Button>
    </div>
  )
}
