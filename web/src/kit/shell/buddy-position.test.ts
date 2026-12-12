import { describe, expect, it } from 'vitest'
import { buddyPosition } from './buddy-position'

const desktop = { width: 1800, height: 921, wide: true, rem: 16 }
const phone = { width: 390, height: 844, wide: false, rem: 16 }
const aspect = 520 / 440

describe('the resting or dragged Don', () => {
  it('keeps the old defaults and measures a saved position from the bottom right', () => {
    expect(buddyPosition(desktop, aspect, null).spot).toEqual({ right: 24, bottom: 24 })
    expect(buddyPosition(phone, aspect, null).spot).toEqual({ right: 16, bottom: 92 })
    const kept = { right: 60, bottom: 200 }
    expect(buddyPosition(phone, aspect, kept).spot).toEqual(kept)
  })

  it('moves an old position off the top bar without losing the preferred position on resize', () => {
    const kept = { right: 160, bottom: 784 }
    expect(buddyPosition(desktop, aspect, kept).y).toBeGreaterThanOrEqual(64)
    expect(buddyPosition(phone, aspect, kept).y).toBeGreaterThanOrEqual(64)
    expect(buddyPosition({ ...desktop, height: 1100 }, aspect, kept).y).toBe(196)
  })

  it('reserves the bottom bar only on narrow screens and follows text scaling', () => {
    const kept = { right: 0, bottom: 0 }
    expect(buddyPosition(desktop, aspect, kept).spot.bottom).toBe(0)
    expect(buddyPosition(phone, aspect, kept).spot.bottom).toBeGreaterThanOrEqual(80)
    expect(buddyPosition({ ...phone, rem: 20 }, aspect, kept).spot.bottom).toBeGreaterThanOrEqual(
      100,
    )
  })

  it('clamps an active drag just like a stored position and saves the clamped result', () => {
    const above = buddyPosition(phone, aspect, null, { x: -50, y: -50 })
    expect(above.x).toBe(0)
    expect(above.y).toBeGreaterThanOrEqual(64)
    const below = buddyPosition(phone, aspect, null, { x: 800, y: 1400 })
    expect(below.spot.right).toBe(0)
    expect(below.y + below.size).toBeLessThanOrEqual(phone.height - 80)
    expect(buddyPosition(phone, aspect, below.spot)).toEqual(below)
  })

  it("goes to the side it is let go near, at the corner's margin, and stays where it is elsewhere", () => {
    const size = 120 * aspect
    const left = buddyPosition(desktop, aspect, null, { x: 30, y: 400 }, true)
    expect(left.x).toBe(24)
    const right = buddyPosition(
      desktop,
      aspect,
      null,
      { x: desktop.width - size - 40, y: 400 },
      true,
    )
    expect(right.spot.right).toBe(24)
    const middle = buddyPosition(desktop, aspect, null, { x: 700, y: 400 }, true)
    expect(middle.x).toBe(700)
    // While it is dragged it follows the pointer to the very edge.
    expect(buddyPosition(desktop, aspect, null, { x: 30, y: 400 }).x).toBe(30)
    expect(buddyPosition(phone, aspect, null, { x: 5, y: 300 }, true).x).toBe(16)
  })

  it('shrinks the Don to fit between both bars in a short viewport', () => {
    const short = { ...phone, height: 220 }
    const { y, size } = buddyPosition(short, aspect, null)
    expect(size).toBeGreaterThan(0)
    expect(y).toBeGreaterThanOrEqual(64)
    expect(y + size).toBeLessThanOrEqual(140)
  })
})
