import { useId, useRef, type KeyboardEvent, type PointerEvent, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowCounterClockwiseIcon,
  ArrowLineDownIcon,
  ArrowLineUpIcon,
  DotsSixVerticalIcon,
  XIcon,
} from '@phosphor-icons/react'
import type { ChartBase } from './api/types'
import { chartText } from './chart-language'
import { SongCover } from './components/song-cover'
import { Button } from './components/ui/button'
import { Input } from './components/ui/input'
import { coverSource } from './cover'
import { dragRow } from './drag-order'
import { keepingFocus } from './keeping-focus'

/** What stays in reach while the list scrolls: what was just done, taking it back, and the way out. */
export function PlaylistOrderBar({
  message,
  saving,
  canUndo,
  undoButton,
  doneButton,
  onUndo,
  onDone,
}: {
  /** The last change in words; '' before the first. */
  message: string
  saving: boolean
  canUndo: boolean
  undoButton: RefObject<HTMLButtonElement | null>
  doneButton: RefObject<HTMLButtonElement | null>
  onUndo: () => void
  onDone: () => void
}) {
  const { t } = useTranslation()
  return (
    <div
      data-testid="playlist-order-bar"
      className="sticky top-20 z-20 flex items-center gap-2 rounded-[28px] bg-card py-2 pr-2 pl-5 shadow-elev-2"
    >
      <div className="min-w-0 flex-1 text-sm">
        <p role="status" className="line-clamp-2 wrap-anywhere">
          {message || t('playlists.arrangeHint')}
        </p>
        {message && (
          <p className="text-xs text-muted-foreground">
            {saving ? t('playlists.saving') : t('playlists.saved')}
          </p>
        )}
      </div>
      <Button
        ref={undoButton}
        variant="ghost"
        className="px-3"
        disabled={!canUndo}
        onClick={onUndo}
      >
        <ArrowCounterClockwiseIcon aria-hidden="true" />
        {t('playlists.undo')}
      </Button>
      <Button ref={doneButton} className="scroll-mt-24" onClick={onDone}>
        {t('playlists.done')}
      </Button>
    </div>
  )
}

/** The row's number, which is also where to type another one. */
function PositionField({
  position,
  count,
  label,
  onChange,
}: {
  position: number
  count: number
  label: string
  /** `entered`: by the Enter key, so the focus is still here to be taken along. */
  onChange: (position: number, entered: boolean) => void
}) {
  const commit = (input: HTMLInputElement, entered: boolean) => {
    const typed = /^\d+$/.test(input.value.trim()) ? Number(input.value) : position
    const wanted = Math.max(1, Math.min(count, typed))
    input.value = String(position)
    if (wanted !== position) onChange(wanted, entered)
  }
  return (
    <Input
      // The browser keeps what is typed; another place starts it anew.
      key={position}
      defaultValue={position}
      inputMode="numeric"
      autoComplete="off"
      enterKeyHint="done"
      maxLength={4}
      aria-label={label}
      title={label}
      className="h-9 w-12 shrink-0 px-1 text-center text-muted-foreground tabular-nums focus:text-foreground"
      onFocus={(event) => event.currentTarget.select()}
      onBlur={(event) => commit(event.currentTarget, false)}
      onKeyDown={(event) => {
        if (event.nativeEvent.isComposing) return
        if (event.key === 'Enter') commit(event.currentTarget, true)
        if (event.key === 'Escape') {
          event.currentTarget.value = String(position)
          event.currentTarget.blur()
        }
      }}
    />
  )
}

/**
 * The owner's view for arranging, one row per song. A song is moved by dragging its handle, with
 * the arrow, Home and End keys on it, by typing its new number, or straight to either end.
 */
export function PlaylistSongOrder({
  charts,
  locked,
  emptied,
  onMove,
  onRemove,
}: {
  charts: ChartBase[]
  /** A song is being added or removed: nothing else changes until that is done. */
  locked: boolean
  /** What has the focus once the last song is out. */
  emptied: RefObject<HTMLElement | null>
  /** `step`: one place by the keyboard, one of several in a row perhaps. */
  onMove: (chart: ChartBase, to: number, step: boolean) => void
  onRemove: (chart: ChartBase) => void
}) {
  const { t, i18n } = useTranslation()
  const list = useRef<HTMLOListElement>(null)
  const keysHint = useId()
  const control = (index: number, name: 'handle' | 'remove') =>
    list.current?.children[index]?.querySelector<HTMLElement>(`[data-control=${name}]`)

  // The focus goes along with the song. The page follows it a step at a time but not across the
  // list, so the next song to be moved is still in view.
  const move = (chart: ChartBase, to: number, step = false) => {
    if (locked) return
    keepingFocus(
      () => onMove(chart, to, step),
      () => [control(to, 'handle')],
      { preventScroll: !step },
    )
  }
  const remove = (chart: ChartBase, index: number) => {
    if (locked) return
    keepingFocus(
      () => onRemove(chart),
      () => [control(Math.min(index, charts.length - 2), 'remove'), emptied.current],
      { preventScroll: true },
    )
  }
  const press = (event: KeyboardEvent, chart: ChartBase, index: number) => {
    const last = charts.length - 1
    const places: Record<string, number> = {
      ArrowUp: index - 1,
      ArrowDown: index + 1,
      Home: 0,
      End: last,
    }
    const to = places[event.key]
    if (to === undefined || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    event.preventDefault()
    if (to !== index && to >= 0 && to <= last) move(chart, to, event.key.startsWith('Arrow'))
  }
  const drag = (event: PointerEvent<HTMLElement>, chart: ChartBase, index: number) => {
    if (locked || !list.current || !event.isPrimary || event.button !== 0) return
    dragRow({
      handle: event.currentTarget,
      pointerId: event.pointerId,
      clientY: event.clientY,
      list: list.current,
      index,
      // Under the site's header and the bar over the list, and above a phone's bottom bar.
      visible: () => ({ top: 144, bottom: window.innerHeight - 72 }),
      onDrop: (to) => move(chart, to),
    })
  }

  return (
    <>
      <p id={keysHint} hidden>
        {t('playlists.moveKeys')}
      </p>
      <ol
        ref={list}
        aria-busy={locked}
        data-testid="playlist-order"
        className="group/order relative divide-y rounded-[28px] bg-card px-2 py-2 shadow-elev-1 [overflow-anchor:none] data-dragging:cursor-grabbing data-dragging:select-none sm:px-4"
      >
        {charts.map((chart, index) => {
          const { title, subtitle } = chartText(chart, i18n.resolvedLanguage)
          const detail = [subtitle, chart.maker || chart.author].filter(Boolean).join(' · ')
          return (
            <li
              key={chart.id}
              className="relative flex min-h-14 items-center gap-1.5 bg-card py-1.5 group-data-dragging/order:transition-transform group-data-dragging/order:duration-150 data-dragged:z-10 data-dragged:rounded-[14px] data-dragged:shadow-elev-3 data-dragged:transition-none motion-reduce:transition-none sm:gap-3"
            >
              <Button
                variant="ghost"
                size="icon-sm"
                data-control="handle"
                className="h-11 cursor-grab touch-none scroll-mt-40 scroll-mb-28 text-muted-foreground active:cursor-grabbing active:not-aria-[haspopup]:translate-y-0"
                aria-label={t('playlists.moveSong', { title })}
                aria-describedby={keysHint}
                onPointerDown={(event) => drag(event, chart, index)}
                onKeyDown={(event) => press(event, chart, index)}
              >
                <DotsSixVerticalIcon weight="bold" aria-hidden="true" className="size-5" />
              </Button>
              <PositionField
                position={index + 1}
                count={charts.length}
                label={t('playlists.position', { title })}
                onChange={(position, entered) =>
                  entered
                    ? move(chart, position - 1)
                    : !locked && onMove(chart, position - 1, false)
                }
              />
              <SongCover
                image={coverSource(chart)}
                categoryIds={chart.categoryIds}
                className="hidden size-10 shrink-0 rounded-[10px] sm:flex"
              />
              <span className="min-w-0 flex-1 pl-1 sm:pl-0">
                <span className="block truncate text-sm font-medium" title={title}>
                  {title}
                </span>
                {detail && (
                  <span className="block truncate text-xs text-muted-foreground" title={detail}>
                    {detail}
                  </span>
                )}
              </span>
              <span className="flex shrink-0 items-center">
                <Button
                  variant="ghost"
                  size="icon"
                  className="max-sm:w-9"
                  disabled={index === 0}
                  aria-label={t('playlists.moveTop', { title })}
                  title={t('playlists.moveTop', { title })}
                  onClick={() => move(chart, 0)}
                >
                  <ArrowLineUpIcon aria-hidden="true" />
                </Button>
                {/* A phone has no room for it: there a large number does the same. */}
                <Button
                  variant="ghost"
                  size="icon"
                  className="max-sm:hidden"
                  disabled={index === charts.length - 1}
                  aria-label={t('playlists.moveBottom', { title })}
                  title={t('playlists.moveBottom', { title })}
                  onClick={() => move(chart, charts.length - 1)}
                >
                  <ArrowLineDownIcon aria-hidden="true" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  data-control="remove"
                  className="text-destructive hover:text-destructive max-sm:w-9"
                  aria-label={t('playlists.removeSong', { title })}
                  title={t('playlists.removeSong', { title })}
                  onClick={() => remove(chart, index)}
                >
                  <XIcon aria-hidden="true" />
                </Button>
              </span>
            </li>
          )
        })}
      </ol>
    </>
  )
}
