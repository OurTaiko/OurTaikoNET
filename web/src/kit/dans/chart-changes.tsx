import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { CheckIcon, WarningIcon } from '@phosphor-icons/react'
import { api, jsonRequest } from '../api/client'
import { endpoints } from '../api/endpoints'
import type { Dan } from '../api/types'
import { chartText } from '../chart-language'
import { RelativeTime } from '../comments'
import { SourceTag } from '../components/source-tag'
import { Button } from '../components/ui/button'
import { danTitle } from '../dan-title'
import { Notice } from '../notifications'
import { danKeys, invalidateDans } from '../queries/dans'
import { queryClient } from '../query/client'
import { danAddress } from '../search/catalogs'
import { useSession } from '../session'
import { chartChanges } from './rules'

/**
 * The songs of locked courses whose charts changed and were not looked at since: a locked course
 * goes on with them as they are, so the site's administrator, whom alone the server tells, is to
 * see that it is still what it should be. Nothing when there are none.
 */
export function ChartChanges({
  dans,
  /** Name each course: where they are not the page's own subject. */
  named = false,
}: {
  dans: Dan[]
  named?: boolean
}) {
  const { t } = useTranslation()
  const changed = dans.filter((dan) => chartChanges(dan).songs.length > 0)
  if (!changed.length) return null
  return (
    <section
      className="space-y-3 rounded-[20px] border border-destructive/40 bg-card p-4 text-sm"
      aria-label={t('dans.chartChanges.heading')}
      data-testid="chart-changes"
    >
      <p className="flex items-start gap-2">
        <WarningIcon className="mt-0.5 size-4 shrink-0 text-destructive" aria-hidden="true" />
        <span>
          <strong className="font-semibold">{t('dans.chartChanges.heading')}</strong>{' '}
          <span className="text-muted-foreground">{t('dans.chartChanges.explained')}</span>
        </span>
      </p>
      <ul className="space-y-3">
        {changed.map((dan) => (
          <Changed key={dan.id} dan={dan} named={named} />
        ))}
      </ul>
    </section>
  )
}

function Changed({ dan, named }: { dan: Dan; named: boolean }) {
  const { t, i18n } = useTranslation()
  const { csrfToken } = useSession()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { songs, latest } = chartChanges(dan)
  const name = danTitle(dan.title, i18n.resolvedLanguage)
  const seen = async () => {
    setBusy(true)
    setError('')
    try {
      // Only up to what is on show: a change that came since stays to be seen.
      const now = await api<Dan>(
        endpoints.danChartChangesSeen(dan.id),
        jsonRequest('POST', { until: latest }, csrfToken),
      )
      queryClient.setQueryData<Dan>(
        danKeys.detail(dan.id),
        (current) => current && { ...now, myVote: current.myVote },
      )
      await invalidateDans()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <div className="min-w-0 flex-[1_1_14rem] space-y-1">
        {named && (
          <Link
            to={danAddress(dan.id)}
            className="font-semibold wrap-anywhere text-link hover:underline"
          >
            {name}
          </Link>
        )}
        <ul className="space-y-1">
          {songs.map(({ song, number, at }) => (
            <li key={number} className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <a
                href={`/${song.chart.source}/charts/${encodeURIComponent(song.chart.id)}`}
                className="wrap-anywhere underline-offset-2 hover:underline"
              >
                {number}.{' '}
                {chartText(song, i18n.resolvedLanguage).title || t('messages.unknownSong')}
              </a>
              <SourceTag source={song.chart.source} />
              <span className="text-xs text-muted-foreground">
                <RelativeTime value={at} />
                {!song.available && ` · ${t('dans.unavailable')}`}
              </span>
            </li>
          ))}
        </ul>
        {error && <Notice>{error}</Notice>}
      </div>
      <Button
        size="sm"
        variant="outline"
        disabled={busy}
        aria-label={t('dans.chartChanges.seenNamed', { name })}
        onClick={() => void seen()}
      >
        <CheckIcon aria-hidden="true" />
        {t('dans.chartChanges.seen')}
      </Button>
    </li>
  )
}
