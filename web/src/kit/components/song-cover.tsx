import type { ReactNode } from 'react'
import { useCardCover } from './card-cover'
import { categoryStripeColor } from '../category-colors'
import { cn } from '../lib/utils'

/** A small dark label that reads over any cover. */
export const coverChip =
  'inline-flex items-center bg-black/75 px-1.5 rounded-md h-5 font-semibold text-[0.6875rem] text-white tabular-nums'

// Only round the label. Playback and editing use the original tempo.
const tempo = new Intl.NumberFormat('en', { maximumFractionDigits: 3, useGrouping: false })

export function formatBpm(bpm?: number) {
  if (bpm === undefined || !Number.isFinite(bpm) || bpm <= 0) return undefined
  return bpm < 0.001 ? '<0.001' : tempo.format(bpm)
}

export function formatDuration(seconds: number) {
  return `${Math.floor(seconds / 60)}:${String(Math.floor(seconds % 60)).padStart(2, '0')}`
}

/**
 * The square top of a song tile: the song's cover, or its first category's colour with a drum
 * face when it has none, and the tempo and length over it. Sits inside a `group` link.
 * What a tile says beyond those goes over the cover too, so the tile below it keeps one height:
 * `children` under the tempo, `corner` in place of the length, `marks` at the bottom right.
 */
export function SongCover({
  image,
  title,
  categoryIds,
  bpm,
  duration,
  className,
  children,
  corner,
  marks,
}: {
  image?: string
  /** Written over the drawn cover of a song without a picture; left out on a small cover. */
  title?: string
  categoryIds?: string[]
  bpm?: number
  /** Seconds; left out when the song has no files yet. */
  duration?: number
  className?: string
  children?: ReactNode
  corner?: ReactNode
  marks?: ReactNode
}) {
  const cover = useCardCover(image)
  const bpmLabel = formatBpm(bpm)
  return (
    <div
      className={cn(
        '@container relative flex justify-center items-center aspect-square overflow-hidden',
        className,
      )}
      style={{ background: categoryStripeColor(categoryIds) }}
    >
      {cover.source ? (
        <img
          src={cover.source}
          alt=""
          loading="lazy"
          decoding="async"
          onError={cover.onError}
          className="size-full object-cover motion-reduce:transform-none group-hover:scale-105 transition-transform motion-reduce:transition-none duration-500 ease-emphasized"
        />
      ) : (
        <>
          <span
            aria-hidden="true"
            className={cn(
              'shadow-[0_0_0_6px_rgb(255_255_255/0.3)] border-[9px] border-white/75 rounded-full w-[44%] aspect-square',
              title && 'opacity-45',
            )}
          />
          {/* The same drawn cover for the same song: its category's colour, the drum's ring,
              and its name; the page names the song beside it, so this one is not read out. */}
          {title && (
            <span
              aria-hidden="true"
              className="absolute inset-x-3 top-1/2 -translate-y-1/2 line-clamp-3 text-center font-extrabold text-[clamp(0.875rem,9cqw,2rem)] text-black/75 leading-tight wrap-anywhere"
            >
              {title}
            </span>
          )}
        </>
      )}
      <div className="top-2 left-2 absolute flex flex-col items-start gap-1 max-w-[calc(100%-1rem)]">
        {bpmLabel && <span className={coverChip}>{bpmLabel} BPM</span>}
        {children}
      </div>
      <div className="top-2 right-2 absolute">
        {corner ??
          (!!duration && duration > 0 && (
            <span className={coverChip}>{formatDuration(duration)}</span>
          ))}
      </div>
      {marks && <div className="right-2 bottom-2 absolute">{marks}</div>}
    </div>
  )
}
