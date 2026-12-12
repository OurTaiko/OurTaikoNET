import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { WarningCircleIcon } from '@phosphor-icons/react'
import { formatLocale } from '../i18n'
import { chartQueries } from '../queries/charts'

/**
 * A chart's update log, for one whose files were replaced: each update with its date, what its
 * owner wrote about it, and a word when plays stopped counting with it, so that a score that
 * left the leaderboard has its reason beside it. Closed until asked for; read when opened.
 */
export function ChartVersions({ id }: { id: string }) {
  const { t, i18n } = useTranslation()
  const answer = useQuery(chartQueries.versions(id)).data
  const versions = answer?.items
  const date = new Intl.DateTimeFormat(formatLocale(i18n.resolvedLanguage ?? 'zh-Hans'), {
    dateStyle: 'medium',
  })
  // A chart as first published has no log; nor is one shown while the answer is not there.
  if (!answer || !versions?.length) return null
  return (
    <details className="mt-3 border-t pt-3 text-sm" data-testid="chart-versions">
      <summary className="w-fit cursor-pointer rounded-md font-semibold text-link outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring">
        {t('versions.title')} · {t('versions.versionN', { n: answer.version })}
      </summary>
      <ol className="mt-2 space-y-3">
        {versions?.map((update) => (
          <li key={update.version} className="space-y-0.5">
            <p className="flex flex-wrap items-baseline gap-x-2 font-semibold">
              {t('versions.versionN', { n: update.version })}
              <time
                dateTime={update.createdAt}
                className="text-xs font-normal text-muted-foreground"
              >
                {date.format(new Date(update.createdAt))}
              </time>
            </p>
            <p
              className={
                update.note ? 'whitespace-pre-wrap wrap-anywhere' : 'text-muted-foreground'
              }
            >
              {update.note || t('versions.noNote')}
            </p>
            {update.scoresReset && (
              <p className="flex items-center gap-1 text-xs text-muted-foreground">
                <WarningCircleIcon aria-hidden="true" className="size-3.5 shrink-0" />
                {t('versions.scoresReset')}
              </p>
            )}
          </li>
        ))}
      </ol>
    </details>
  )
}
