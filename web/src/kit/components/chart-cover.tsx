import { chartText } from '../chart-language'
import { i18n } from '../i18n'
import { useTranslation } from 'react-i18next'
import { MusicNotesIcon } from '@phosphor-icons/react'
import { endpoints } from '../api/endpoints'
import { cn } from '../lib/utils'
import { CoverUploadDialog } from './cover-dialog'
import type { ChartBase } from '../api/types'
import { coverSource, type SavedCover } from '../cover'
import { categoryStripeColor } from '../category-colors'
import { useCardCover } from './card-cover'

export function ChartCover({ chart, className }: { chart: ChartBase; className?: string }) {
  const { t } = useTranslation()
  const source = coverSource(chart)
  const cover = useCardCover(source)
  return (
    <div
      className={cn(
        'flex aspect-square items-center justify-center overflow-hidden rounded-[16px] bg-muted ring-1 ring-foreground/5 ring-inset sm:rounded-[20px]',
        className,
      )}
    >
      {cover.source ? (
        <img
          src={cover.source}
          alt={t('messages.songCoverAlt', {
            title: chartText(chart, i18n.resolvedLanguage).title,
          })}
          className="size-full object-contain"
          onError={cover.onError}
        />
      ) : (
        <div className="size-full" style={{ color: categoryStripeColor(chart.categoryIds) }}>
          {/* The title is alongside the sleeve, so the drawn cover can be just the drum. */}
          <svg viewBox="0 0 160 160" aria-hidden="true" className="size-full bg-current">
            <path d="M0 0H160L0 160Z" fill="white" opacity=".12" />
            {[70, 80, 90, 100].map((r) => (
              <circle
                key={r}
                cx="80"
                cy="80"
                r={r}
                fill="none"
                stroke="white"
                strokeOpacity=".22"
                strokeWidth="2"
              />
            ))}
            <circle cx="80" cy="85" r="58" fill="black" opacity=".16" />
            <circle cx="80" cy="80" r="58" fill="white" fillOpacity=".95" />
            <circle cx="80" cy="80" r="45" fill="currentColor" />
            <circle cx="80" cy="80" r="45" fill="black" opacity=".1" />
            {Array.from({ length: 16 }, (_, i) => (
              <circle
                key={i}
                cx="80"
                cy="28.5"
                r="2"
                fill="currentColor"
                transform={`rotate(${i * 22.5} 80 80)`}
              />
            ))}
            <MusicNotesIcon x="52" y="52" size={56} weight="fill" color="white" />
          </svg>
          <span className="sr-only">
            {source ? t('messages.coverTemporarilyUnavailable') : t('messages.noCover')}
          </span>
        </div>
      )}
    </div>
  )
}

// Owners and administrators replace covers from the chart page's management actions.
export function CoverDialog({
  chart,
  onSaved,
  onDismiss,
}: {
  chart: ChartBase
  onSaved: (saved: SavedCover) => void
  onDismiss: () => void
}) {
  const { t } = useTranslation()
  return (
    <CoverUploadDialog
      title={t('messages.changeSongCover')}
      endpoint={endpoints.cover(chart.id)}
      onSaved={onSaved}
      onDismiss={onDismiss}
    />
  )
}
