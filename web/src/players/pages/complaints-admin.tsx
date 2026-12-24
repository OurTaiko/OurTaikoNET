import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import { ChoiceSelect } from '@players/components/choice-select'
import { Notice } from '@players/notice'
import { useSession } from '@players/session'
import { Button } from '@sitekit/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@sitekit/components/ui/tabs'
import { UserAvatar } from '@sitekit/components/user-avatar'
import { formatLocale } from '@sitekit/i18n'
import { useNotification } from '@sitekit/notification-context'
import { queryClient } from '@sitekit/query/client'

type Person = { id: string; nickname: string; avatarPath: string }
type Status = 'pending' | 'resolved'
/** One player's report of another (the server's internal/moderation). */
type Complaint = {
  id: string
  player: Person
  reporter: Person
  reason: 'behavior' | 'name' | 'appearance' | 'cheating' | 'other'
  detail: string
  context: { lobbyId?: string; cabinetId?: number }
  createdAt: string
  resolvedAt: string | null
  resolvedBy: Person | null
}
type ComplaintPage = {
  items: Complaint[]
  total: number
  page: number
  pageSize: number
  /** Whether the server runs world mode, whose hall a player can be taken out of. */
  canRemove: boolean
}

const statuses: Status[] = ['pending', 'resolved']
/** How long a player may be kept out, in minutes, with the words for each. */
const durations = [
  { minutes: 10, unit: 'minutes', count: 10 },
  { minutes: 60, unit: 'hours', count: 1 },
  { minutes: 24 * 60, unit: 'days', count: 1 },
  { minutes: 7 * 24 * 60, unit: 'days', count: 7 },
] as const
const complaintsKey = ['complaints'] as const

// 玩家举报: what players reported of one another in the game's world mode, for the site's
// administrator to read and mark resolved, and to take a player out of the hall for a while.
export function ComplaintsAdminPage() {
  const { t } = useTranslation()
  const session = useSession()
  const allowed = !!session.user?.siteAdmin
  const [status, setStatus] = useState<Status>('pending')
  const [page, setPage] = useState(1)
  const list = useQuery({
    queryKey: [...complaintsKey, status, page],
    queryFn: ({ signal }) =>
      api<ComplaintPage>(endpoints.playerComplaints(status, page), { signal }),
    enabled: allowed,
  })
  if (session.loading) return null
  if (!allowed) return <Navigate to="/" replace />
  const answer = list.data
  const pages = answer ? Math.max(1, Math.ceil(answer.total / answer.pageSize)) : 1
  return (
    <div className="space-y-6">
      <header className="space-y-1">
        <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">
          {t('complaints.heading')}
        </h1>
        <p className="text-sm text-muted-foreground">{t('complaints.intro')}</p>
      </header>
      <Tabs
        value={status}
        onValueChange={(value) => {
          setStatus(value as Status)
          setPage(1)
        }}
      >
        <TabsList aria-label={t('complaints.status')}>
          {statuses.map((id) => (
            <TabsTrigger key={id} value={id}>
              {t(`complaints.statuses.${id}`)}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>
      {list.error && !answer && <Notice>{list.error.message}</Notice>}
      {answer?.items.length === 0 && (
        <p className="py-8 text-center text-muted-foreground">{t('complaints.none')}</p>
      )}
      <ul className="space-y-3">
        {answer?.items.map((complaint) => (
          <Row key={complaint.id} complaint={complaint} canRemove={answer.canRemove} />
        ))}
      </ul>
      {pages > 1 && (
        <nav className="flex items-center justify-center gap-3" aria-label={t('tagAdmin.pages')}>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={page <= 1}
            onClick={() => setPage(page - 1)}
          >
            {t('scores.previous')}
          </Button>
          <span className="text-sm tabular-nums">
            {page} / {pages}
          </span>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={page >= pages}
            onClick={() => setPage(page + 1)}
          >
            {t('scores.next')}
          </Button>
        </nav>
      )}
    </div>
  )
}

function Row({ complaint, canRemove }: { complaint: Complaint; canRemove: boolean }) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const { confirm, notify } = useNotification()
  const [minutes, setMinutes] = useState<number>(durations[1].minutes)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { player, reporter, context } = complaint
  const name = (person: Person) => person.nickname || t('complaints.unnamed')
  const when = (at: string) =>
    new Date(at).toLocaleString(formatLocale(i18n.language), {
      dateStyle: 'medium',
      timeStyle: 'short',
    })
  const lasting = durations.map(({ minutes: value, unit, count }) => ({
    value: String(value),
    label: t(`complaints.${unit}`, { count }),
  }))
  const act = async (what: () => Promise<unknown>) => {
    setBusy(true)
    setError('')
    try {
      await what()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const resolve = () =>
    act(async () => {
      await api(
        endpoints.resolveComplaint(complaint.id),
        jsonRequest('POST', undefined, session.csrfToken),
      )
      await queryClient.invalidateQueries({ queryKey: complaintsKey })
    })
  const remove = async () => {
    const words = {
      name: name(player),
      time: lasting.find((entry) => entry.value === String(minutes))?.label,
    }
    const yes = await confirm({
      message: t('complaints.confirmRemove', words),
      confirmLabel: t('complaints.remove'),
      destructive: true,
    })
    if (!yes) return
    await act(async () => {
      await api(
        endpoints.worldRemoval(player.id),
        jsonRequest('POST', { minutes }, session.csrfToken),
      )
      notify(t('complaints.removed', words))
    })
  }
  const where = [
    context.lobbyId && t('complaints.lobby', { id: context.lobbyId }),
    context.cabinetId && t('complaints.cabinet', { id: context.cabinetId }),
  ].filter(Boolean)
  return (
    <li className="flex flex-col gap-3 rounded-[20px] bg-card p-4 shadow-elev-1 sm:flex-row sm:items-center">
      <div className="min-w-0 flex-1 space-y-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <UserAvatar nickname={name(player)} avatarPath={player.avatarPath} className="size-8" />
          <Link
            className="font-bold underline-offset-2 hover:underline wrap-anywhere"
            to={`/players/${player.id}`}
          >
            {name(player)}
          </Link>
          <span className="rounded-full border px-2 py-0.5 text-xs">
            {t(`complaints.reasons.${complaint.reason}`)}
          </span>
        </div>
        {complaint.detail && (
          <p className="rounded-[14px] bg-muted p-3 text-sm wrap-anywhere whitespace-pre-wrap">
            {complaint.detail}
          </p>
        )}
        <p className="text-xs text-muted-foreground tabular-nums">
          {[
            t('complaints.reported', { name: name(reporter), at: when(complaint.createdAt) }),
            ...where,
          ].join(' · ')}
        </p>
        {complaint.resolvedAt && (
          <p className="text-xs text-muted-foreground tabular-nums">
            {t('complaints.resolved', {
              by: complaint.resolvedBy?.nickname || t('complaints.someone'),
              at: when(complaint.resolvedAt),
            })}
          </p>
        )}
        {error && <Notice>{error}</Notice>}
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-2">
        {canRemove && (
          <>
            <ChoiceSelect
              label={t('complaints.duration')}
              value={String(minutes)}
              onValueChange={(value) => setMinutes(Number(value))}
              items={lasting}
              disabled={busy}
            />
            <Button
              type="button"
              size="sm"
              variant="destructive"
              disabled={busy}
              onClick={() => void remove()}
            >
              {t('complaints.remove')}
            </Button>
          </>
        )}
        {!complaint.resolvedAt && (
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={resolve}>
            {t('complaints.resolve')}
          </Button>
        )}
      </div>
    </li>
  )
}
