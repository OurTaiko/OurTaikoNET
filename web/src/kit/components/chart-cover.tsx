import { chartText } from '../chart-language'
import { i18n } from '../i18n'
import { useTranslation } from 'react-i18next'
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
        'flex aspect-square items-center justify-center overflow-hidden rounded-[28px] bg-muted shadow-elev-1',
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
        <div
          className="@container relative flex size-full items-center justify-center"
          style={{ background: categoryStripeColor(chart.categoryIds) }}
        >
          <span
            aria-hidden="true"
            className="aspect-square w-[44%] rounded-full border-[14px] border-white/75 opacity-45 shadow-[0_0_0_9px_rgb(255_255_255/0.3)] sm:border-[20px] sm:shadow-[0_0_0_13px_rgb(255_255_255/0.3)]"
          />
          {/* As SongCover draws a song without a picture, at this size. */}
          <span
            aria-hidden="true"
            className="absolute inset-x-6 top-1/2 line-clamp-3 -translate-y-1/2 text-center text-[clamp(1.25rem,9cqw,2.75rem)] leading-tight font-extrabold wrap-anywhere text-black/75"
          >
            {chartText(chart, i18n.resolvedLanguage).title}
          </span>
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
