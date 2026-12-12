import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { Difficulty } from '../api/types'
import { formatLocale } from '../i18n'
import { scoreQueries } from '../queries/scores'
import { useSession } from '../session'
import { Crown } from './score-marks'

/**
 * The signed-in player's own record on the chosen block, where they pick a difficulty: their
 * best score with the best crown and how often they played it, linked to that play's page.
 * Nothing for a visitor, or until the answer is there.
 */
export function MyRecord({ difficulty }: { difficulty: Difficulty | undefined }) {
  const { t, i18n } = useTranslation()
  const { user } = useSession()
  const answer = useQuery({
    ...scoreQueries.bestOfBlock(user?.id ?? '', difficulty?.id ?? 0),
    enabled: !!user && !!difficulty?.id,
  })
  if (!user || !answer.data) return null
  const best = answer.data.items[0]
  return (
    <div className="mt-3 border-t pt-3 text-sm" data-testid="my-record">
      <h3 className="text-xs font-bold text-muted-foreground">{t('record.title')}</h3>
      {best ? (
        <Link
          to={`/scores/${encodeURIComponent(best.id)}`}
          aria-label={t('record.open')}
          className="-mx-2 mt-1 flex items-center gap-3 rounded-[14px] px-2 py-1.5 outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring"
        >
          <Crown status={best.bestClearStatus ?? best.ClearStatus} />
          <span className="font-mono text-base font-bold tabular-nums">
            {best.score.toLocaleString(formatLocale(i18n.resolvedLanguage ?? 'zh-Hans'))}
          </span>
          <span className="ml-auto text-xs text-muted-foreground tabular-nums">
            {t('record.plays', { n: best.playCount ?? 1 })}
          </span>
        </Link>
      ) : (
        <p className="mt-1 text-muted-foreground">{t('record.none')}</p>
      )}
    </div>
  )
}
