// A manager names a chart's owners (PUT …/charts/{id}/owners): the list they save replaces the
// one the chart had, the first of it in the uploader's place.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { XIcon } from '@phosphor-icons/react'
import { api, jsonRequest } from './api/client'
import { endpoints } from './api/endpoints'
import type { ChartBase } from './api/types'
import { chartOwners } from './chart-owners'
import { UserSearch } from './collaborations'
import { Badge } from './components/ui/badge'
import { Button } from './components/ui/button'
import { UserAvatar } from './components/user-avatar'
import { Modal, Notice } from './notifications'
import { useNotification } from './notification-context'
import { chartWritten } from './queries/chart-writes'
import { useSession } from './session'

/** An owner as the dialog lists them. */
type Owner = { id: string; nickname?: string | null; avatarPath?: string }

/**
 * Whether the chart's owners can be changed: one that people own. An official chart is the
 * built-in account's and stays so.
 */
export function ownersChangeable(chart: ChartBase): boolean {
  return chartOwners(chart).length > 0
}

/** The list with the user taken out if they are in it, and added at its end if not. */
export function toggleOwner<O extends { id: string }>(owners: O[], user: O): O[] {
  return owners.some((owner) => owner.id === user.id)
    ? owners.filter((owner) => owner.id !== user.id)
    : [...owners, user]
}

/** The list with the owner of that ID first, the others in their order. */
export function ownerFirst<O extends { id: string }>(owners: O[], id: string): O[] {
  return [
    ...owners.filter((owner) => owner.id === id),
    ...owners.filter((owner) => owner.id !== id),
  ]
}

export function ChartOwnersDialog<C extends ChartBase>({
  chart,
  onDismiss,
  onSaved,
}: {
  chart: C
  onDismiss: () => void
  /** The chart with its owners now; the dialog is done. */
  onSaved: (chart: C) => void
}) {
  const { t } = useTranslation()
  const { csrfToken } = useSession()
  const { notify } = useNotification()
  const current: Owner[] = chartOwners(chart)
  const [owners, setOwners] = useState(current)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const name = (user: Owner) => user.nickname || t('messages.unknownMember')
  const unchanged =
    owners.length === current.length && owners.every((owner, i) => owner.id === current[i].id)
  const save = async () => {
    setBusy(true)
    setError('')
    try {
      const saved = await api<C>(
        endpoints.chartOwners(chart.id),
        jsonRequest('PUT', { userIds: owners.map((owner) => owner.id) }, csrfToken),
      )
      onSaved(saved)
      void chartWritten(saved.id, saved)
      notify(t('chartOwners.saved'), 'success')
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      title={t('chartOwners.title')}
      onDismiss={onDismiss}
      busy={busy}
      actions={
        <Button
          disabled={owners.length === 0 || unchanged || busy}
          data-testid="chart-owners-save"
          onClick={() => void save()}
        >
          {busy ? t('chartOwners.saving') : t('chartOwners.save')}
        </Button>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('chartOwners.description')}</p>
        {error && <Notice>{error}</Notice>}
        <section aria-labelledby="chart-owners-chosen" className="space-y-2">
          <h3 id="chart-owners-chosen" className="text-sm font-bold">
            {t('chartOwners.chosen')}
          </h3>
          {owners.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('chartOwners.none')}</p>
          ) : (
            <ul className="space-y-2" data-testid="chart-owners-list">
              {owners.map((owner, i) => (
                <li
                  key={owner.id}
                  className="flex items-center gap-3 rounded-xl bg-muted/40 p-3 text-sm"
                >
                  <UserAvatar
                    nickname={name(owner)}
                    avatarPath={owner.avatarPath}
                    className="size-8"
                  />
                  <span className="min-w-0 flex-1 truncate">{name(owner)}</span>
                  {i === 0 ? (
                    <Badge variant="secondary">{t('chartOwners.first')}</Badge>
                  ) : (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={busy}
                      aria-label={t('chartOwners.makeFirstLabel', { name: name(owner) })}
                      onClick={() => setOwners(ownerFirst(owners, owner.id))}
                    >
                      {t('chartOwners.makeFirst')}
                    </Button>
                  )}
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    disabled={busy}
                    aria-label={t('chartOwners.remove', { name: name(owner) })}
                    onClick={() => setOwners(toggleOwner(owners, owner))}
                  >
                    <XIcon className="size-4" aria-hidden="true" />
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </section>
        <UserSearch
          disabled={busy}
          pressed={(id) => owners.some((owner) => owner.id === id)}
          note={() => null}
          onChoose={(user) => setOwners(toggleOwner<Owner>(owners, user))}
        />
      </div>
    </Modal>
  )
}
