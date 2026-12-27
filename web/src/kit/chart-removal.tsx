// Deleting a chart, asked first. A manager deleting someone else's chart is also asked which rule
// it breaks: its owners are then told, by a notice on the site and by email. They may still
// delete it without telling anybody.
import { useId, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api, jsonRequest } from './api/client'
import { endpoints } from './api/endpoints'
import type { ChartBase, UserBase } from './api/types'
import { isChartOwner } from './chart-owners'
import { ownersChangeable } from './chart-owners-dialog'
import { Button } from './components/ui/button'
import { DialogClose } from './components/ui/dialog'
import { Label } from './components/ui/label'
import { Textarea } from './components/ui/textarea'
import { Modal } from './notifications'
import { useNotification } from './notification-context'
import { chartDeleted } from './queries/chart-writes'
import { isRemovalReason, removalReasons, type RemovalReason } from './removal-reasons'
import { useSession } from './session'

/** What the manager chose: a rule, to tell nobody, or nothing yet. */
export type RemovalChoice = RemovalReason | 'silent' | null

/** Whether deleting the chart asks for a reason: a manager's deletion of a chart others own. */
export function asksReason(chart: ChartBase, user: UserBase | null | undefined): boolean {
  return !!user?.isAdmin && !isChartOwner(chart, user.id) && ownersChangeable(chart)
}

/** Whether the choice is complete: "other" says nothing without a note. */
export function removalReady(choice: RemovalChoice, note: string): boolean {
  return choice !== null && (choice !== 'other' || note.trim() !== '')
}

export function ChartRemovalDialog({
  chart,
  onDismiss,
}: {
  chart: ChartBase
  onDismiss: () => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const session = useSession()
  const navigate = useNavigate()
  const { notify } = useNotification()
  const [busy, setBusy] = useState(false)
  const [choice, setChoice] = useState<RemovalChoice>(null)
  const [note, setNote] = useState('')
  const asks = asksReason(chart, session.user)
  const tells = asks && isRemovalReason(choice)
  const remove = async () => {
    setBusy(true)
    try {
      if (tells)
        await api(
          endpoints.chartRemoval(chart.id),
          jsonRequest('POST', { reason: choice, note: note.trim() }, session.csrfToken),
        )
      else await api(endpoints.chart(chart.id), jsonRequest('DELETE', {}, session.csrfToken))
      onDismiss()
      navigate(asks ? '/' : '/me/charts')
      void chartDeleted(chart.id)
      notify(t(tells ? 'chartRemoval.removed' : 'messages.chartDeleted'), 'success')
    } catch (e) {
      onDismiss()
      notify((e as Error).message, 'error')
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      title={t('messages.deleteThisChart')}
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
          <Button
            type="button"
            variant="destructive"
            size="default"
            disabled={busy || (asks && !removalReady(choice, note))}
            onClick={remove}
          >
            {busy ? t('messages.deleting') : t('messages.confirmDeletion')}
          </Button>
        </>
      }
    >
      {asks ? (
        <div className="space-y-4">
          <p>{t('messages.deleteChartText')}</p>
          <fieldset disabled={busy} className="space-y-1">
            <legend className="mb-2 text-sm font-medium text-foreground">
              {t('chartRemoval.which')}
            </legend>
            {([...removalReasons, 'silent'] as const).map((option) => (
              <label
                key={option}
                className="flex min-h-10 cursor-pointer items-center gap-3 rounded-xl px-3 py-2 text-sm text-foreground transition-colors hover:bg-muted/50 has-checked:bg-muted has-focus-visible:ring-2 has-focus-visible:ring-ring"
              >
                <input
                  type="radio"
                  name={`${id}-reason`}
                  value={option}
                  checked={choice === option}
                  onChange={() => setChoice(option)}
                  className="size-4 shrink-0 accent-primary outline-none"
                />
                {option === 'silent'
                  ? t('chartRemoval.silent')
                  : t(`chartRemoval.reason.${option}`)}
              </label>
            ))}
          </fieldset>
          {tells && (
            <div className="space-y-2">
              <Label htmlFor={`${id}-note`}>
                {t(choice === 'other' ? 'chartRemoval.noteRequired' : 'chartRemoval.note')}
              </Label>
              <Textarea
                id={`${id}-note`}
                value={note}
                maxLength={500}
                disabled={busy}
                required={choice === 'other'}
                aria-describedby={`${id}-told`}
                onChange={(event) => setNote(event.target.value)}
              />
              <p id={`${id}-told`} className="text-sm text-muted-foreground">
                {t('chartRemoval.told')}
              </p>
            </div>
          )}
        </div>
      ) : (
        t('messages.deleteChartText')
      )}
    </Modal>
  )
}
