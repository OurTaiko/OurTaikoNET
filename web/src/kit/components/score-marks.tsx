// What marks a play wherever plays are shown: its crown, its rank, how accurate it was.
import { useTranslation } from 'react-i18next'
import { CrownSimpleIcon, UsersIcon } from '@phosphor-icons/react'
import whiteIcon from 'otview/skin/Graphics/game/rank_result_anim/s74.png'
import bronzeIcon from 'otview/skin/Graphics/game/rank_result_anim/s76.png'
import silverIcon from 'otview/skin/Graphics/game/rank_result_anim/s78.png'
import goldIcon from 'otview/skin/Graphics/game/rank_result_anim/s80.png'
import pinkIcon from 'otview/skin/Graphics/game/rank_result_anim/s82.png'
import purpleIcon from 'otview/skin/Graphics/game/rank_result_anim/s84.png'
import kiwamiIcon from 'otview/skin/Graphics/game/rank_result_anim/s86.png'
import { cn } from '../lib/utils'
import { Badge } from './ui/badge'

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

/** The mark of a play made by two together, on one machine or on two; nothing for any other play. */
export function TwoPlayerMark({ play }: { play: { twoPlayer: boolean; remote: boolean } }) {
  const { t } = useTranslation()
  if (!play.twoPlayer) return null
  return (
    <Badge variant="outline">
      <UsersIcon weight="fill" aria-hidden="true" />
      {t(play.remote ? 'plays.remoteTwoPlayer' : 'plays.twoPlayer')}
    </Badge>
  )
}

// The ranks a score takes against its block's kiwami line, 1–7, by the game's names and its
// default skin's icons (the ones its Generated/ScoreRank prefabs show). The chart player's package
// brings that part of the skin along. The names stay Japanese.
const ranks = [
  { name: '白粋', icon: whiteIcon },
  { name: '銅粋', icon: bronzeIcon },
  { name: '銀粋', icon: silverIcon },
  { name: '金雅', icon: goldIcon },
  { name: '桃雅', icon: pinkIcon },
  { name: '紫雅', icon: purpleIcon },
  { name: '極', icon: kiwamiIcon },
]

/** The name of a score rank (1–7); '' for none (0) and for a play that has none (null). */
export function scoreRankName(rank: number | null | undefined) {
  return rank ? (ranks[rank - 1]?.name ?? '') : ''
}

/**
 * A play's rank as the game's icon, sized for a row of plays unless `className` says otherwise;
 * nothing for a play without a rank.
 */
export function ScoreRankIcon({
  rank,
  className,
}: {
  rank: number | null | undefined
  className?: string
}) {
  const { t } = useTranslation()
  const found = rank ? ranks[rank - 1] : undefined
  if (!found) return null
  return (
    <img
      src={found.icon}
      alt={`${t('plays.rank')} ${found.name}`}
      title={found.name}
      draggable={false}
      className={cn('size-8 shrink-0 object-contain', className)}
    />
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

/**
 * The scores of plays, oldest first, as the points [x, y] of a line in a box of `width` by
 * `height`; none for fewer than two plays.
 */
export function trend(
  scores: number[],
  width: number,
  height: number,
  pad = 4,
): [number, number][] {
  if (scores.length < 2) return []
  const low = Math.min(...scores)
  const span = Math.max(...scores) - low || 1
  return scores.map((value, index) => [
    pad + (index / (scores.length - 1)) * (width - pad * 2),
    height - pad - ((value - low) / span) * (height - pad * 2),
  ])
}
