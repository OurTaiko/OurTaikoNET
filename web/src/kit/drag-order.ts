// Dragging a row of a list to another place in it, by mouse, pen or finger. While a row is dragged
// nothing is rendered: the rows are only shifted, and the list changes once it is let go.

export type RowBox = { top: number; height: number }

/** The list with the item at `from` taken out and put back at `to`. */
export function moved<T>(items: T[], from: number, to: number): T[] {
  const next = [...items]
  next.splice(to, 0, ...next.splice(from, 1))
  return next
}

/** Where the row at `from` lands `offset` pixels away: past each row it covers half of. */
export function dropIndex(rows: RowBox[], from: number, offset: number): number {
  const top = rows[from].top + offset
  const bottom = top + rows[from].height
  const middle = ({ top, height }: RowBox) => top + height / 2
  let to = from
  while (to < rows.length - 1 && middle(rows[to + 1]) < bottom) to++
  while (to > 0 && to <= from && middle(rows[to - 1]) > top) to--
  return to
}

// How near the edge of what is visible the page scrolls by itself, and how fast at the very edge.
const edge = 72
const fastest = 1400

/** Pixels a second to scroll with the pointer at `y`, between the edges `top` and `bottom`. */
export function scrollSpeed(y: number, top: number, bottom: number): number {
  const into = y < top + edge ? y - (top + edge) : y > bottom - edge ? y - (bottom - edge) : 0
  return Math.max(-1, Math.min(1, into / edge)) * fastest
}

/**
 * Follows the pointer that went down on `handle` and calls `onDrop` with the row's new place when
 * it is let go somewhere else. Escape, or the browser taking the pointer away, puts it back.
 * `list` has `data-dragging` meanwhile, and the row `data-dragged`.
 */
export function dragRow({
  handle,
  pointerId,
  clientY,
  list,
  index,
  visible,
  onDrop,
}: {
  handle: HTMLElement
  pointerId: number
  clientY: number
  list: HTMLElement
  index: number
  /** The part of the window the list can be seen in, without the bars over it. */
  visible: () => { top: number; bottom: number }
  onDrop: (to: number) => void
}) {
  const items = [...list.children] as HTMLElement[]
  const rows = items.map((item) => ({ top: item.offsetTop, height: item.offsetHeight }))
  const row = rows[index]
  const last = rows[rows.length - 1]
  const start = clientY + window.scrollY
  const listening = new AbortController()
  const { signal } = listening
  let y = clientY
  let to = index
  let frame = 0
  let before = performance.now()

  const place = () => {
    const offset = Math.max(
      rows[0].top - row.top,
      Math.min(last.top + last.height - row.top - row.height, y + window.scrollY - start),
    )
    items[index].style.transform = `translateY(${offset}px)`
    const next = dropIndex(rows, index, offset)
    if (next === to) return
    to = next
    items.forEach((item, i) => {
      if (i === index) return
      const shift = i > index && i <= to ? -row.height : i < index && i >= to ? row.height : 0
      item.style.transform = shift ? `translateY(${shift}px)` : ''
    })
  }
  const end = (dropped: boolean) => {
    if (signal.aborted) return
    listening.abort()
    cancelAnimationFrame(frame)
    delete list.dataset.dragging
    delete items[index].dataset.dragged
    for (const item of items) item.style.transform = ''
    if (dropped && to !== index) onDrop(to)
  }
  const tick = (now: number) => {
    // The list left the page under the pointer.
    if (!handle.isConnected) return end(false)
    const { top, bottom } = visible()
    const speed = scrollSpeed(y, top, bottom)
    if (speed)
      window.scrollBy({ top: (speed * Math.min(50, now - before)) / 1000, behavior: 'instant' })
    before = now
    place()
    frame = requestAnimationFrame(tick)
  }

  list.dataset.dragging = ''
  items[index].dataset.dragged = ''
  handle.setPointerCapture(pointerId)
  const ours = (then: (event: PointerEvent) => void) => (event: PointerEvent) => {
    if (event.pointerId === pointerId) then(event)
  }
  handle.addEventListener(
    'pointermove',
    ours((event) => (y = event.clientY)),
    { signal },
  )
  handle.addEventListener(
    'pointerup',
    ours((event) => {
      y = event.clientY
      place()
      end(true)
    }),
    { signal },
  )
  handle.addEventListener(
    'lostpointercapture',
    ours(() => end(false)),
    { signal },
  )
  window.addEventListener(
    'keydown',
    (event) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      end(false)
    },
    { signal },
  )
  frame = requestAnimationFrame(tick)
}
