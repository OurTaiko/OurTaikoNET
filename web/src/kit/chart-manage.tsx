// What a chart's owners and its source's managers do with it, from its page: a wrench button
// among the page's actions opens a dialog that lists what the viewer may do. A choice closes the
// list and opens its own dialog or page. The API decides; the list only leaves out what it would
// refuse.
import { useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { Updater } from '@tanstack/react-query'
import { CaretRightIcon, WrenchIcon } from '@phosphor-icons/react'
import { api, jsonRequest } from './api/client'
import { endpoints } from './api/endpoints'
import type { ChartBase, UserBase } from './api/types'
import { chartOwners, isChartOwner } from './chart-owners'
import { statusMoves, useStatusChange, type StatusMove } from './chart-status'
import { ChartOwnersDialog, ownersChangeable } from './chart-owners-dialog'
import { CollaborationDialog } from './collaborations'
import { CoverDialog } from './components/chart-cover'
import { Button } from './components/ui/button'
import { DialogClose } from './components/ui/dialog'
import { coverSource } from './cover'
import { cn } from './lib/utils'
import { Modal } from './notifications'
import { useNotification } from './notification-context'
import { chartDeleted } from './queries/chart-writes'
import { useSession } from './session'
import { useSite } from './site'

/** A chart as its page has it: one registered without its files yet has hasFiles false. */
export type ManagedChart = ChartBase & { hasFiles?: boolean }

/** Whether the viewer manages the chart: one of its owners, or a manager of its source. */
export function canManageChart(chart: ChartBase, user: UserBase | null | undefined): boolean {
  return isChartOwner(chart, user?.id) || !!user?.isAdmin
}

/** A change of status the list offers: every one but publishing, which is the status notice's. */
type ManagedStatusMove = Exclude<StatusMove, 'published'>

export type ManageAction =
  | 'files'
  | 'editor'
  | 'information'
  | 'cover'
  | 'collaborators'
  | 'leave'
  | 'owners'
  | ManagedStatusMove
  | 'delete'

/** What the viewer may do with the chart, in the list's order: nothing for anyone else. */
export function manageActions(
  chart: ManagedChart,
  user: UserBase | null | undefined,
): ManageAction[] {
  if (!canManageChart(chart, user)) return []
  const owner = isChartOwner(chart, user?.id)
  return [
    'files',
    // A chart without files has nothing to open in the editor.
    ...(chart.hasFiles !== false ? (['editor'] as const) : []),
    'information',
    'cover',
    // Inviting a co-owner and giving up one's own share are an owner's, not a manager's.
    ...(owner ? (['collaborators'] as const) : []),
    ...(owner && chartOwners(chart).length > 1 ? (['leave'] as const) : []),
    // Naming the chart's owners outright is a manager's alone.
    ...(user?.isAdmin && ownersChangeable(chart) ? (['owners'] as const) : []),
    ...statusMoves(chart.status, !!user?.isAdmin).filter(
      (move): move is ManagedStatusMove => move !== 'published',
    ),
    'delete',
  ]
}

const itemClassName =
  'flex min-h-11 w-full items-center justify-between gap-3 rounded-md text-left text-sm text-foreground transition-colors hover:text-link focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none'

/** The dialog on show: the list, or what one of its choices opened. */
type Open =
  'list' | 'information' | 'cover' | 'collaborators' | 'leave' | 'owners' | 'delete' | null

/**
 * The manage button of a chart's page with its dialogs; nothing for a viewer who manages nothing
 * of the chart. Keyed by the chart, so another chart starts with every dialog closed.
 */
export function ChartManage({
  chart,
  setChart,
  className,
}: {
  chart: ManagedChart
  /** Puts the chart as changed on the page, as the page's other writes do. */
  setChart: (change: Updater<ManagedChart | undefined, ManagedChart | undefined>) => void
  className?: string
}) {
  const { t } = useTranslation()
  const { EditMetadata } = useSite()
  const session = useSession()
  const navigate = useNavigate()
  const { notify } = useNotification()
  const [open, setOpen] = useState<Open>(null)
  const [busy, setBusy] = useState(false)
  // A notice of something saved hands focus back here: the dialog that saved it is gone by then.
  const button = useRef<HTMLButtonElement>(null)
  const status = useStatusChange(chart, (saved) => setChart(saved))
  const actions = manageActions(chart, session.user)
  if (actions.length === 0) return null
  // A dialog stays only while the viewer may still do what it is for.
  const shown = open === 'list' || (open && actions.includes(open)) ? open : null
  const hasFiles = chart.hasFiles !== false
  // Give up one's share of a co-owned chart; the other owners keep it.
  const leave = async () => {
    setBusy(true)
    try {
      await api(endpoints.chartOwnership(chart.id), jsonRequest('DELETE', {}, session.csrfToken))
      setOpen(null)
      setChart(await api<ManagedChart>(endpoints.chartDetail(chart.id)))
      notify(t('collaboration.left'), 'success')
    } catch (e) {
      setOpen(null)
      notify((e as Error).message, 'error')
    } finally {
      setBusy(false)
    }
  }
  const remove = async () => {
    setBusy(true)
    try {
      await api(endpoints.chart(chart.id), jsonRequest('DELETE', {}, session.csrfToken))
      setOpen(null)
      navigate('/me/charts')
      void chartDeleted(chart.id)
      notify(t('messages.chartDeleted'), 'success')
    } catch (e) {
      setOpen(null)
      notify((e as Error).message, 'error')
    } finally {
      setBusy(false)
    }
  }
  const caret = (
    <CaretRightIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
  )
  const item = (action: ManageAction) => {
    switch (action) {
      case 'files':
        return (
          <Link className={itemClassName} to={`/charts/${chart.id}/update`}>
            {hasFiles ? t('messages.updateSongAndCharts') : t('messages.uploadChartFiles')}
            {caret}
          </Link>
        )
      case 'editor':
        return (
          <Link className={itemClassName} to={`/charts/${chart.id}/edit`}>
            {t('editor.open')}
            {caret}
          </Link>
        )
      case 'information':
        return (
          <button type="button" className={itemClassName} onClick={() => setOpen('information')}>
            {t('messages.editInformation')}
            {caret}
          </button>
        )
      case 'cover':
        return (
          <button type="button" className={itemClassName} onClick={() => setOpen('cover')}>
            {coverSource(chart) ? t('messages.changeCover') : t('messages.addCover')}
            {caret}
          </button>
        )
      case 'collaborators':
        return (
          <button type="button" className={itemClassName} onClick={() => setOpen('collaborators')}>
            {t('collaboration.add')}
            {caret}
          </button>
        )
      case 'leave':
        return (
          <button type="button" className={itemClassName} onClick={() => setOpen('leave')}>
            {t('collaboration.leave')}
          </button>
        )
      case 'owners':
        return (
          <button type="button" className={itemClassName} onClick={() => setOpen('owners')}>
            {t('chartOwners.open')}
            {caret}
          </button>
        )
      case 'hidden':
      case 'hidden-by-admin':
        return (
          <button
            type="button"
            className={itemClassName}
            onClick={() => {
              setOpen(null)
              status.ask(action)
            }}
          >
            {t(`chartStatus.move.${action}`)}
          </button>
        )
      case 'delete':
        return (
          <button
            type="button"
            className={cn(itemClassName, 'text-destructive hover:text-destructive')}
            onClick={() => setOpen('delete')}
          >
            {t('messages.deleteChart')}
          </button>
        )
    }
  }
  const dismiss = () => setOpen(null)
  const cancel = (
    <DialogClose render={<Button type="button" variant="outline" size="default" />} disabled={busy}>
      {t('messages.cancel')}
    </DialogClose>
  )
  return (
    <>
      <Button
        ref={button}
        variant="secondary"
        size="icon-lg"
        className={className}
        aria-label={t('messages.manageChart')}
        title={t('messages.manageChart')}
        aria-haspopup="dialog"
        data-testid="chart-manage"
        onClick={() => setOpen('list')}
      >
        <WrenchIcon size={18} aria-hidden="true" />
      </Button>
      {shown === 'list' && (
        <Modal title={t('messages.manageChart')} actions={null} onDismiss={dismiss}>
          <ul className="divide-y" data-testid="chart-manage-list">
            {actions.map((action) => (
              <li key={action}>{item(action)}</li>
            ))}
          </ul>
        </Modal>
      )}
      {status.dialog}
      {shown === 'information' && (
        <EditMetadata
          chart={chart}
          csrf={session.csrfToken}
          onDismiss={dismiss}
          onSaved={(updated) => {
            setChart(updated as ManagedChart)
            setOpen(null)
            notify(t('messages.chartInformationSaved'), 'success', '', button)
          }}
        />
      )}
      {shown === 'cover' && (
        <CoverDialog
          chart={chart}
          onDismiss={dismiss}
          onSaved={({ coverHash, songCoverPath }) =>
            setChart((current) =>
              current?.id === chart.id ? { ...current, coverHash, songCoverPath } : current,
            )
          }
        />
      )}
      {shown === 'collaborators' && <CollaborationDialog chart={chart} onDismiss={dismiss} />}
      {shown === 'owners' && (
        <ChartOwnersDialog
          chart={chart}
          onDismiss={dismiss}
          onSaved={(saved) => {
            setChart(saved)
            setOpen(null)
          }}
        />
      )}
      {shown === 'leave' && (
        <Modal
          title={t('collaboration.leaveTitle')}
          busy={busy}
          onDismiss={dismiss}
          actions={
            <>
              {cancel}
              <Button
                type="button"
                variant="destructive"
                size="default"
                disabled={busy}
                onClick={leave}
              >
                {busy ? t('collaboration.leavingNow') : t('collaboration.leaveConfirm')}
              </Button>
            </>
          }
        >
          {t('collaboration.leaveDescription')}
        </Modal>
      )}
      {shown === 'delete' && (
        <Modal
          title={t('messages.deleteThisChart')}
          busy={busy}
          onDismiss={dismiss}
          actions={
            <>
              {cancel}
              <Button
                type="button"
                variant="destructive"
                size="default"
                disabled={busy}
                onClick={remove}
              >
                {busy ? t('messages.deleting') : t('messages.confirmDeletion')}
              </Button>
            </>
          }
        >
          {t('messages.deleteChartText')}
        </Modal>
      )}
    </>
  )
}
