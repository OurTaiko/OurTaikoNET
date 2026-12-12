// Positions are kept relative to the whole window, independently of the bars that are visible
// right now. Only save a new spot after a drag, not when a resize moves the Don out of the way.
export type Spot = { right: number; bottom: number }
export type Viewport = { width: number; height: number; wide: boolean; rem: number }

// How near a side of the window a dropped Don must be to go to it.
const snapReach = 56

export function buddyPosition(
  { width, height, wide, rem }: Viewport,
  aspect: number,
  spot: Spot | null,
  dragAt?: { x: number; y: number } | null,
  /** The drag has ended: a Don let go near a side of the window goes to that side. */
  settle = false,
) {
  // Frame's h-16 header, and on phones the bottom-3 bar with py-1.5 and min-h-14 links.
  const top = 4 * rem
  const bottom = wide ? 0 : 5 * rem
  const size = Math.max(0, Math.min(120, width / aspect, height - top - bottom))
  const rightEdge = Math.max(0, width - size * aspect)
  const bottomEdge = height - size
  const away = spot ?? { right: wide ? 24 : 16, bottom: wide ? 24 : 92 }
  let x = Math.max(0, Math.min(dragAt?.x ?? rightEdge - away.right, rightEdge))
  // Within reach of a side it rests at the margin the corner has, not a little off the edge.
  if (settle) {
    const margin = Math.min(wide ? 24 : 16, rightEdge / 2)
    if (x <= snapReach) x = margin
    else if (rightEdge - x <= snapReach) x = rightEdge - margin
  }
  const y = Math.max(top, Math.min(dragAt?.y ?? bottomEdge - away.bottom, bottomEdge - bottom))
  return { x, y, size, spot: { right: rightEdge - x, bottom: bottomEdge - y } }
}
