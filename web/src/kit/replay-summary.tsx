import { useTranslation } from 'react-i18next'
import type { ScoreReplay } from './api/types'
import type { PlayerReplayResult } from './embedded-player-protocol'

// A replay played to the end: the play as the player judged it again, and how early or late its
// hits were. A count that differs from the stored score means the recording was not shown as it
// was played (a chart or a player of another version).
export function ReplaySummary({
  replay,
  result,
  locale,
  named = false,
}: {
  replay: ScoreReplay
  result: PlayerReplayResult
  locale: string
  /** Say whose result it is, where there are two. */
  named?: boolean
}) {
  const { t } = useTranslation()
  const stored = replay.score
  const differs =
    result.score !== stored.score ||
    result.good !== stored.good ||
    result.ok !== stored.ok ||
    result.bad !== stored.bad
  const ms = (value: number | null) =>
    value === null
      ? t('messages.replayNoTiming')
      : t('messages.replayMilliseconds', {
          value:
            (value > 0 ? '+' : '') + value.toLocaleString(locale, { maximumFractionDigits: 1 }),
        })
  // A spread has no sign.
  const deviation = (value: number | null) =>
    value === null
      ? t('messages.replayNoTiming')
      : t('messages.replayMilliseconds', {
          value: value.toLocaleString(locale, { maximumFractionDigits: 1 }),
        })
  const title = named
    ? `${t('messages.replaySummary')} · ${replay.nickname}`
    : t('messages.replaySummary')
  const rows: [string, string][] = [
    [t('messages.score'), result.score.toLocaleString(locale)],
    [t('messages.good'), result.good.toLocaleString(locale)],
    [t('messages.ok'), result.ok.toLocaleString(locale)],
    [t('messages.bad'), result.bad.toLocaleString(locale)],
    [t('messages.drumroll'), result.drumroll.toLocaleString(locale)],
    [t('messages.replayMaxCombo'), result.maxCombo.toLocaleString(locale)],
    [t('messages.replayMeanOffset'), ms(result.meanMs)],
    [t('messages.replayDeviation'), deviation(result.deviationMs)],
    [t('messages.replayEarly'), result.early.toLocaleString(locale)],
    [t('messages.replayLate'), result.late.toLocaleString(locale)],
  ]
  return (
    <section
      className="space-y-3 rounded-xl border p-4 text-sm"
      aria-label={title}
      data-testid="replay-summary"
    >
      <h3 className="font-extrabold wrap-anywhere">{title}</h3>
      {differs && <p role="alert">{t('messages.replayDiffers')}</p>}
      <dl className="grid grid-cols-2 gap-x-6 gap-y-1 sm:grid-cols-5">
        {rows.map(([label, value]) => (
          <div key={label} className="flex flex-col">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      <p className="text-muted-foreground">{t('messages.replayOffsetNote')}</p>
    </section>
  )
}
