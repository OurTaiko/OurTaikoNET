// Positions are kept relative to the whole window, independently of the bars that are visible
// right now. Only save a new spot after a drag, not when a resize moves the Don out of the way.
export type Spot = { right: number; bottom: number }
export type Viewport = { width: number; height: number; wide: boolean; rem: number }

export function buddyPosition(
  { width, height, wide, rem }: Viewport,
  aspect: number,
  spot: Spot | null,
  dragAt?: { x: number; y: number } | null,
) {
  // Frame's h-16 header, and on phones the bottom-3 bar with py-1.5 and min-h-14 links.
  const top = 4 * rem
  const bottom = wide ? 0 : 5 * rem
  const size = Math.max(0, Math.min(120, width / aspect, height - top - bottom))
  const rightEdge = Math.max(0, width - size * aspect)
  const bottomEdge = height - size
  const away = spot ?? { right: wide ? 24 : 16, bottom: wide ? 24 : 92 }
  const x = Math.max(0, Math.min(dragAt?.x ?? rightEdge - away.right, rightEdge))
  const y = Math.max(top, Math.min(dragAt?.y ?? bottomEdge - away.bottom, bottomEdge - bottom))
  return { x, y, size, spot: { right: rightEdge - x, bottom: bottomEdge - y } }
}
