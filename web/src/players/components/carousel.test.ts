import { describe, expect, it } from 'vitest'
import { driftStep } from './carousel'

describe('driftStep', () => {
  it('moves 28 CSS pixels a second', () => {
    expect(driftStep(10, 500, 0, 0.5).at).toBeCloseTo(24)
  })

  it('wraps at the second copy, and not while its place is unknown', () => {
    expect(driftStep(99.9, 100, 100, 1).at).toBeCloseTo(2.7)
    expect(driftStep(99.9, 100, 0, 1).at).toBeCloseTo(102.7)
  })

  it('puts the shown place on the device pixel grid', () => {
    // a 120 Hz frame at a pixel ratio of 2: 0.23 px, under half a device pixel
    const frame = driftStep(40, 1000 / 120, 0, 0.5)
    expect(frame.shown).toBe(40)
    expect(driftStep(frame.at, 1000 / 120, 0, 0.5).shown).toBe(40.5)
    expect(driftStep(40, 1000 / 120, 0, 1).shown).toBe(40)
  })
})
