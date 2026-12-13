// A chart's status (README, "A chart's status"): only a published chart is on show; its owners
// and the source's managers still find a draft or a hidden one, here marked, and change it from
// its page (PUT /charts/{id}/status).
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, jsonRequest } from './api/client'
import { endpoints } from './api/endpoints'
import type { ChartBase, ChartStatus } from './api/types'
import { isChartOwner } from './chart-owners'
import { Badge } from './components/ui/badge'
import { Button } from './components/ui/button'
import { DialogClose } from './components/ui/dialog'
import { EventPicker, entryBlock, useEvents } from './events'
import { cn } from './lib/utils'
import { Modal } from './notifications'
import { useNotification } from './notification-context'
import { chartWritten } from './queries/chart-writes'
import { useSession } from './session'

/** The statuses an owner's list can be narrowed to, `all` first. */
export const myChartStatuses = ['all', 'published', 'draft', 'hidden', 'hidden-by-admin'] as const
export type MyChartStatus = (typeof myChartStatuses)[number]

/** A mark beside a chart that is not on show; nothing for a published one. */
export function ChartStatusBadge({
  status,
  className,
}: {
  status: ChartStatus | undefined
  className?: string
}) {
  const { t } = useTranslation()
  if (!status || status === 'published') return null
  return (
    <Badge
      variant={status === 'hidden-by-admin' ? 'destructive' : 'secondary'}
      className={className}
      data-testid="chart-status"
    >
      {t(`chartStatus.${status}`)}
    </Badge>
  )
}

/** A status a chart can be moved to: never back to a draft. */
export type StatusMove = Exclude<ChartStatus, 'draft'>

/** The statuses a chart can be moved to by the viewer, from what it is: the API decides. */
export function statusMoves(status: ChartStatus, manager: boolean): StatusMove[] {
  switch (status) {
    case 'draft':
      return ['published']
    case 'published':
      return manager ? ['hidden', 'hidden-by-admin'] : ['hidden']
    case 'hidden':
      return manager ? ['published', 'hidden-by-admin'] : ['published']
    case 'hidden-by-admin':
      return manager ? ['published', 'hidden'] : []
  }
}

/**
 * Whether a move may enter the chart in an event: the first publication of a draft, by one of
 * its owners (a manager who is none publishes it into no event). The API decides.
 */
export function movesIntoEvent(chart: ChartBase, to: StatusMove, userId?: string): boolean {
  return chart.status === 'draft' && to === 'published' && isChartOwner(chart, userId)
}

function SaveStatus({
  to,
  disabled,
  onSave,
}: {
  to: StatusMove
  disabled: boolean
  onSave: () => void
}) {
  const { t } = useTranslation()
  return (
    <Button type="button" variant="default" size="default" disabled={disabled} onClick={onSave}>
      {t(`chartStatus.move.${to}`)}
    </Button>
  )
}

/** Publishes a draft, once the event chosen for it (if any) can be entered: the picker says why not. */
function PublishInEvent({
  eventId,
  busy,
  onSave,
}: {
  eventId: string
  busy: boolean
  onSave: () => void
}) {
  const { events } = useEvents()
  const block = entryBlock(events?.find((event) => event.id === eventId))
  return <SaveStatus to="published" disabled={busy || !!block} onSave={onSave} />
}

/** The dialog that confirms a change of status, with the choice of an event where there is one. */
function StatusDialog({
  to,
  busy,
  onDismiss,
  onSave,
  event,
}: {
  to: StatusMove
  busy: boolean
  onDismiss: () => void
  onSave: () => void
  event?: { value: string; onChange: (id: string) => void }
}) {
  const { t } = useTranslation()
  return (
    <Modal
      title={t(`chartStatus.ask.${to}`)}
      busy={busy}
      onDismiss={onDismiss}
      actions={
        <>
          <DialogClose
            render={<Button type="button" variant="outline" size="default" />}
            disabled={busy}
          >
            {t('messages.cancel')}
          </DialogClose>
          {event ? (
            <PublishInEvent eventId={event.value} busy={busy} onSave={onSave} />
          ) : (
            <SaveStatus to={to} disabled={busy} onSave={onSave} />
          )}
        </>
      }
    >
      <p>{t(`chartStatus.explain.${to}`)}</p>
      {event && (
        <div className="border-t pt-4" data-testid="draft-event">
          <EventPicker value={event.value} disabled={busy} onChange={event.onChange} />
        </div>
      )}
    </Modal>
  )
}

/** Changes of a chart's status: `ask` opens the dialog that confirms and saves one. */
function useStatusChange<C extends ChartBase>(chart: C, onSaved: (chart: C) => void) {
  const { t } = useTranslation()
  const session = useSession()
  const { notify } = useNotification()
  const [asked, setAsked] = useState<StatusMove | null>(null)
  // The event a draft is entered in as it is published, '' for none. It is kept when publishing
  // fails, so that asking again starts from the same choice.
  const [eventId, setEventId] = useState('')
  const [busy, setBusy] = useState(false)
  const manager = !!session.user?.isAdmin
  const save = async (status: StatusMove) => {
    setBusy(true)
    try {
      const saved = await api<C>(
        endpoints.chartStatus(chart.id),
        jsonRequest(
          'PUT',
          eventId && movesIntoEvent(chart, status, session.user?.id)
            ? { status, eventId }
            : { status },
          session.csrfToken,
        ),
      )
      setAsked(null)
      onSaved(saved)
      void chartWritten(saved.id, saved)
      notify(t(`chartStatus.done.${status}`), 'success')
    } catch (e) {
      setAsked(null)
      notify((e as Error).message, 'error')
    } finally {
      setBusy(false)
    }
  }
  const dialog = asked && (
    <StatusDialog
      to={asked}
      busy={busy}
      onDismiss={() => setAsked(null)}
      onSave={() => void save(asked)}
      event={
        movesIntoEvent(chart, asked, session.user?.id)
          ? { value: eventId, onChange: setEventId }
          : undefined
      }
    />
  )
  return { manager, moves: statusMoves(chart.status, manager), ask: setAsked, busy, dialog }
}

/**
 * What the chart's page says of a chart that is not on show to its owners and the managers, with
 * the button that publishes it when the viewer may. Nothing for a published chart.
 */
export function ChartStatusNotice<C extends ChartBase>({
  chart,
  onSaved,
}: {
  chart: C
  onSaved: (chart: C) => void
}) {
  const { t } = useTranslation()
  const { manager, moves, ask, busy, dialog } = useStatusChange(chart, onSaved)
  if (chart.status === 'published') return null
  return (
    <section
      role="status"
      data-testid="chart-status-notice"
      className={cn(
        'flex flex-wrap items-center justify-between gap-3 rounded-[20px] border p-4 text-sm',
        chart.status === 'hidden-by-admin'
          ? 'border-destructive/40 bg-destructive/5'
          : 'border-border bg-muted/50',
      )}
    >
      <div className="min-w-0 space-y-1">
        <p className="flex items-center gap-2 font-bold">
          <ChartStatusBadge status={chart.status} />
          {t(`chartStatus.title.${chart.status}`)}
        </p>
        <p className="text-muted-foreground">
          {t(`chartStatus.notice.${chart.status}`)}
          {chart.status === 'hidden-by-admin' && !manager && ` ${t('chartStatus.askManager')}`}
        </p>
      </div>
      {moves.includes('published') && (
        <Button type="button" size="default" disabled={busy} onClick={() => ask('published')}>
          {t('chartStatus.move.published')}
        </Button>
      )}
      {dialog}
    </section>
  )
}

/** The manage list's changes of status: each the viewer may make but publishing (the notice's). */
export function ChartStatusActions<C extends ChartBase>({
  chart,
  onSaved,
  className,
}: {
  chart: C
  onSaved: (chart: C) => void
  className: string
}) {
  const { t } = useTranslation()
  const { moves, ask, dialog } = useStatusChange(chart, onSaved)
  return (
    <>
      {moves
        .filter((status) => status !== 'published')
        .map((status) => (
          <li key={status}>
            <button type="button" className={className} onClick={() => ask(status)}>
              {t(`chartStatus.move.${status}`)}
            </button>
          </li>
        ))}
      {dialog}
    </>
  )
}

/** Whether a new chart's form was sent by its save-as-draft button (marked `data-draft`). */
export function sentAsDraft(e: FormEvent): boolean {
  const submitter = (e.nativeEvent as SubmitEvent).submitter
  return submitter instanceof HTMLElement && submitter.dataset.draft !== undefined
}
