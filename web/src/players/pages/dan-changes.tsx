import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api, jsonRequest } from '@players/api/client'
import { Notice } from '@players/notice'
import { useSession } from '@players/session'
import { endpoints } from '@sitekit/api/endpoints'
import type { DanChangeReview, DanSong } from '@sitekit/api/types'
import { chartText } from '@sitekit/chart-language'
import { Button } from '@sitekit/components/ui/button'
import { Label } from '@sitekit/components/ui/label'
import { Textarea } from '@sitekit/components/ui/textarea'
import { danTitle } from '@sitekit/dan-title'
import { ExamTable } from '@sitekit/dans/parts'
import { formatLocale } from '@sitekit/i18n'
import { packRoles } from '@sitekit/dans/rules'
import { danKeys, danQueries, invalidateDans } from '@sitekit/queries/dans'
import { queryClient } from '@sitekit/query/client'
import { danAddress } from '@sitekit/search/catalogs'

// 段位审核: the requests to change the songs and conditions of fixed 段位 courses, for the managers
// of either source, and the site's administrator, to approve, which gives the course what was asked (it stays fixed), or to
// return with a reply. The course's maker is told either way.
export function DanChangesPage() {
  const { t } = useTranslation()
  const session = useSession()
  const allowed = packRoles(session.user).manages
  const queue = useQuery({ ...danQueries.changeQueue(), enabled: allowed })
  if (session.loading) return null
  if (!allowed) return <Navigate to="/" replace />
  return (
    <div className="space-y-6">
      <header className="space-y-1">
        <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">
          {t('danAdmin.heading')}
        </h1>
        <p className="text-sm text-muted-foreground">{t('danAdmin.intro')}</p>
      </header>
      {queue.error && <Notice>{queue.error.message}</Notice>}
      {queue.data?.length === 0 && (
        <p className="py-6 text-center text-muted-foreground">{t('danAdmin.empty')}</p>
      )}
      <ul className="space-y-4">
        {queue.data?.map((change) => (
          <Request key={change.id} change={change} />
        ))}
      </ul>
    </div>
  )
}

function Songs({ songs }: { songs: DanSong[] }) {
  const { t, i18n } = useTranslation()
  return (
    <ol className="list-inside list-decimal space-y-1 text-sm">
      {songs.map((song, i) => (
        <li key={i} className={song.available ? '' : 'text-destructive'}>
          {chartText(song, i18n.resolvedLanguage).title || song.chart.id} ·{' '}
          {t(`shell.${song.chart.source}`)} · {t(`dans.courses.${song.chart.course}`)} ·{' '}
          {t(`dans.sides.${song.chart.side}`)} ★{song.level}
          {song.hidden && ` · ${t('dans.hiddenTitle')}`}
          {!song.available && ` · ${t('dans.changed')}`}
        </li>
      ))}
    </ol>
  )
}

function Request({ change }: { change: DanChangeReview }) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const [reply, setReply] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const decide = async (approve: boolean) => {
    setBusy(true)
    setError('')
    try {
      await api(
        endpoints.danChangeDecision(change.id),
        jsonRequest('POST', { approve, reply: reply.trim() }, session.csrfToken),
      )
      await queryClient.invalidateQueries({ queryKey: danKeys.changes() })
      // An approved one changed its course.
      if (approve) void invalidateDans()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const course = change.course
  return (
    <li className="space-y-4 rounded-[20px] bg-card p-4 shadow-elev-1">
      <div className="flex flex-wrap items-baseline gap-2">
        <Link
          className="font-bold underline-offset-2 hover:underline wrap-anywhere"
          to={danAddress(course.id)}
        >
          {danTitle(course.title, i18n.resolvedLanguage)}
        </Link>
        <code className="text-xs">{course.code}</code>
        <span className="text-xs text-muted-foreground">
          {t('danAdmin.asked', {
            owner: course.owner || t('dans.unknownOwner'),
            at: new Date(change.createdAt).toLocaleString(formatLocale(i18n.language), {
              dateStyle: 'medium',
              timeStyle: 'short',
            }),
          })}
        </span>
      </div>
      <p className="rounded-[14px] bg-muted p-3 text-sm wrap-anywhere whitespace-pre-wrap">
        {change.request}
      </p>
      <div className="grid gap-4 md:grid-cols-2">
        <div className="min-w-0 space-y-2">
          <h3 className="text-sm font-semibold text-muted-foreground">{t('danAdmin.now')}</h3>
          <Songs songs={course.songs} />
          <div className="overflow-x-auto">
            <ExamTable dan={course} />
          </div>
        </div>
        <div className="min-w-0 space-y-2">
          <h3 className="text-sm font-semibold text-muted-foreground">{t('danAdmin.asked_for')}</h3>
          <Songs songs={change.songs} />
          <div className="overflow-x-auto">
            <ExamTable dan={change} />
          </div>
        </div>
      </div>
      {error && <Notice>{error}</Notice>}
      <div className="space-y-2">
        <Label htmlFor={`reply-${change.id}`}>{t('danAdmin.reply')}</Label>
        <Textarea
          id={`reply-${change.id}`}
          maxLength={500}
          value={reply}
          onChange={(e) => setReply(e.target.value)}
        />
      </div>
      <div className="flex gap-2">
        <Button type="button" size="sm" disabled={busy} onClick={() => void decide(true)}>
          {t('danAdmin.approve')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={busy || !reply.trim()}
          onClick={() => void decide(false)}
        >
          {t('danAdmin.return')}
        </Button>
      </div>
    </li>
  )
}
