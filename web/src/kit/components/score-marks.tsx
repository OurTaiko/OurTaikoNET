// What marks a play wherever plays are shown: its crown, its rank, how accurate it was.
import { useTranslation } from 'react-i18next'
import { CrownSimpleIcon } from '@phosphor-icons/react'
import { cn } from '../lib/utils'

const crownKeys = ['plays.crown.clear', 'plays.crown.fullCombo', 'plays.crown.allGood'] as const
// The crown's colours, as in the game: silver, gold, rainbow.
const crownColors = ['text-zinc-400', 'text-amber-500', 'text-fuchsia-500']

/** The name of a clear status (1 cleared, 2 full combo, 3 all good); '' for none. */
export function useCrownName(status: number) {
  const { t } = useTranslation()
  return status >= 1 && status <= 3 ? t(crownKeys[status - 1]) : ''
}

// ClearStatus: 0 none, 1 cleared (silver), 2 full combo (gold), 3 all good (rainbow).
export function Crown({ status, className }: { status: number; className?: string }) {
  const label = useCrownName(status)
  if (!label) return <span className="text-muted-foreground">—</span>
  return (
    <span title={label} aria-label={label} className="inline-flex">
      <CrownSimpleIcon weight="fill" className={cn('size-5', crownColors[status - 1], className)} />
    </span>
  )
}

// The ranks a score takes against its block's kiwami line, as the game names and colours them
// (fixed colours, like the difficulties'): 1–6 白粋 to 紫雅, 7 極. The names stay Japanese.
const ranks = [
  { name: '白粋', style: { background: '#f1efe9', color: '#4a4640' } },
  { name: '銅粋', style: { background: '#b9703f', color: '#fff' } },
  { name: '銀粋', style: { background: '#8f9bab', color: '#fff' } },
  { name: '金粋', style: { background: '#d39b12', color: '#fff' } },
  { name: '桃雅', style: { background: '#e0609a', color: '#fff' } },
  { name: '紫雅', style: { background: '#7c4fd0', color: '#fff' } },
  {
    name: '極',
    style: {
      background: 'linear-gradient(135deg,#f65040,#f3b13c 35%,#5bbf7a 60%,#4f9fe0 80%,#a05ad8)',
      color: '#fff',
    },
  },
]

/** The name of a score rank (1–7); '' for none (0) and for a play that has none (null). */
export function scoreRankName(rank: number | null | undefined) {
  return rank ? (ranks[rank - 1]?.name ?? '') : ''
}

/**
 * A play's rank. `chip` is a line-height label for rows of plays, and shows nothing for a play
 * without a rank; `medal` is the round one a play's own page leads with, which keeps its place
 * with a dash.
 */
export function ScoreRankBadge({
  rank,
  form = 'chip',
  className,
}: {
  rank: number | null | undefined
  form?: 'chip' | 'medal'
  className?: string
}) {
  const { t } = useTranslation()
  const found = rank ? ranks[rank - 1] : undefined
  if (form === 'chip')
    return found ? (
      <span
        style={found.style}
        aria-label={`${t('plays.rank')} ${found.name}`}
        className={cn(
          'inline-flex h-[1.375rem] items-center rounded-[7px] px-1.5 text-xs font-bold whitespace-nowrap',
          className,
        )}
      >
        {found.name}
      </span>
    ) : null
  return (
    <span
      style={found?.style}
      aria-label={found ? `${t('plays.rank')} ${found.name}` : t('plays.noRank')}
      className={cn(
        'inline-grid size-24 shrink-0 place-items-center rounded-full font-extrabold shadow-elev-1',
        found
          ? found.name.length > 1
            ? 'text-3xl'
            : 'text-5xl'
          : 'bg-muted text-3xl text-muted-foreground',
        className,
      )}
    >
      {found?.name ?? '—'}
    </span>
  )
}

/**
 * How accurate a play was, in percent: a 良 counts whole and a 可 half, over every note judged.
 * Null for a play without a judged note.
 */
export function accuracy(play: { good: number; ok: number; bad: number }): number | null {
  const notes = play.good + play.ok + play.bad
  return notes > 0 ? ((play.good + play.ok * 0.5) / notes) * 100 : null
}

/** The scores of plays, oldest first, as the points of a line in a box of `width` by `height`. */
export function trend(scores: number[], width: number, height: number, pad = 4): string {
  if (scores.length < 2) return ''
  const low = Math.min(...scores)
  const span = Math.max(...scores) - low || 1
  return scores
    .map((value, index) => {
      const x = pad + (index / (scores.length - 1)) * (width - pad * 2)
      const y = height - pad - ((value - low) / span) * (height - pad * 2)
      return `${x.toFixed(1)},${y.toFixed(1)}`
    })
    .join(' ')
}
