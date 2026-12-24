// A manager gives a chart to another user (PUT …/charts/{id}/owner): the user takes the
// uploader's place among the chart's owners, and its collaborators stay.
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, jsonRequest } from './api/client'
import { endpoints } from './api/endpoints'
import type { ChartBase, PublicUser } from './api/types'
import { chartOwners } from './chart-owners'
import { UserSearch } from './collaborations'
import { Button } from './components/ui/button'
import { Modal, Notice } from './notifications'
import { useNotification } from './notification-context'
import { chartWritten } from './queries/chart-writes'
import { useSession } from './session'

/**
 * Whether the chart can be given to someone: one that people own. An official chart is the
 * built-in account's and stays so.
 */
export function transferable(chart: ChartBase): boolean {
  return chartOwners(chart).length > 0
}

export function TransferDialog<C extends ChartBase>({
  chart,
  onDismiss,
  onSaved,
}: {
  chart: C
  onDismiss: () => void
  /** The chart with its new owners; the dialog is done. */
  onSaved: (chart: C) => void
}) {
  const { t } = useTranslation()
  const { csrfToken } = useSession()
  const { notify } = useNotification()
  const [selected, setSelected] = useState<PublicUser | null>(null)
  const [pending, setPending] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  // Another list no longer shows the selected user.
  const clearSelection = useCallback(() => {
    setSelected(null)
    setError('')
  }, [])
  const current = chartOwners(chart)[0]
  const name = (user: { nickname?: string | null }) => user.nickname || t('messages.unknownMember')
  const transfer = async () => {
    if (!selected) return
    setBusy(true)
    setError('')
    try {
      const saved = await api<C>(
        endpoints.chartOwner(chart.id),
        jsonRequest('PUT', { userId: selected.id }, csrfToken),
      )
      onSaved(saved)
      void chartWritten(saved.id, saved)
      notify(t('chartTransfer.done', { name: name(selected) }), 'success')
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      title={t('chartTransfer.title')}
      onDismiss={onDismiss}
      busy={busy}
      actions={
        <Button
          variant="destructive"
          disabled={!selected || busy || pending}
          data-testid="chart-transfer-confirm"
          onClick={() => void transfer()}
        >
          {busy
            ? t('chartTransfer.working')
            : selected
              ? t('chartTransfer.confirmTo', { name: name(selected) })
              : t('chartTransfer.confirm')}
        </Button>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-muted-foreground">
          {t('chartTransfer.description', { name: current ? name(current) : '' })}
        </p>
        {error && <Notice>{error}</Notice>}
        <UserSearch
          disabled={busy}
          pressed={(id) => selected?.id === id}
          note={(user) => (user.id === current?.id ? t('chartTransfer.current') : null)}
          onChoose={setSelected}
          onSearch={clearSelection}
          onPendingChange={setPending}
        />
      </div>
    </Modal>
  )
}
