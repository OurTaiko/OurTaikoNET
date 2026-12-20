// The Don's animator: its motions, and the game's stepping (Chara3D.Update and SetBeat). The clock
// it is given is the page's in a preview and a chart's in a player: that one starts before zero (a
// play's lead-in), stands still (a pause), goes back (a seek) and runs at any speed, and is read
// at whatever rate the screen draws.

import { describe, expect, it } from 'vitest'
import { DonAnim, DonAnimator, donMotionNames } from './chara'
import { FacePlayer, parseFaceTimelines } from './face'

// animations.glb's names: the 26 motions, then their _mirror versions with miss6 before miss.
function motionNames(): string[] {
  const snake = donMotionNames.map((n) => 'don_' + n.replace(/(?<!^)([A-Z])/g, '_$1').toLowerCase())
  const mirrored = snake.map((n) => n + '_mirror')
  ;[mirrored[14], mirrored[15]] = [mirrored[15], mirrored[14]]
  return [...snake, ...mirrored]
}

const frames = 11
const loopFrames = frames - 1
const motions = { names: motionNames(), frameCounts: motionNames().map(() => frames) }
const timelines = parseFaceTimelines([
  {
    id: 46, // DON_NORMAL's
    type: 'texture_change',
    duration: 1000,
    loop: true,
    textures: [
      [0, 650, 4],
      [650, 1000, 0],
    ],
  },
])

const bpm = 120
const beatMs = 60000 / bpm
/** A keyframe of a one-shot, which lasts a beat; DON_NORMAL lasts four. */
const shotFrameMs = beatMs / loopFrames
const normalFrameMs = (beatMs * 4) / loopFrames

function animator(now = 0): DonAnimator {
  const a = new DonAnimator(motions, timelines, 12, now)
  a.bpm = bpm
  return a
}

/** Runs the clock from `from` to `to` in steps of `step` ms, without a chart beat. Returns the last time given. */
function runClock(a: DonAnimator, from: number, to: number, step: number): number {
  let t = from
  for (; t <= to; t += step) a.update(t)
  return t - step
}

describe('DonAnimator: motions', () => {
  it('starts on DON_NORMAL with its face timeline', () => {
    const a = animator()
    expect(a.animIndex).toBe(DonAnim.Normal)
    expect(a.face).toBe(4)
    a.update(700)
    expect(a.face).toBe(0)
  })

  it('returns a one-shot to the loop it interrupted, a beat later', () => {
    const a = animator()
    a.setAnim(DonAnim.SelectLoop, 0)
    a.setAnim(DonAnim.Combo, 0)
    expect(a.animIndex).toBe(DonAnim.Combo)
    runClock(a, 0, beatMs * 0.7, 1)
    expect(a.animIndex).toBe(DonAnim.Combo)
    runClock(a, beatMs * 0.7, beatMs * 1.05, 1)
    expect(a.animIndex).toBe(DonAnim.SelectLoop)
    expect(a.isLooping).toBe(true)
  })

  it('does not return a chained one-shot to the one it cut off', () => {
    const a = animator()
    a.setAnim(DonAnim.Combo, 0)
    a.setAnim(DonAnim.FullCombo, 0)
    runClock(a, 0, beatMs * 1.05, 1)
    expect(a.animIndex).toBe(DonAnim.Normal)
  })

  it('plays the mirrored motions when turned round, miss at 41 and miss6 at 40', () => {
    const a = animator()
    a.setMirror(true, 0)
    expect(a.animIndex).toBe(DonAnim.Normal + 26)
    a.setAnim(DonAnim.Miss, 0)
    expect(a.animIndex).toBe(41)
    expect(a.animName(a.animIndex)).toBe('don_miss_mirror')
    a.setAnim(DonAnim.Miss6, 0)
    expect(a.animIndex).toBe(40)
    expect(a.animName(a.animIndex)).toBe('don_miss6_mirror')
    a.setMirror(false, 0)
    expect(a.animIndex).toBe(DonAnim.Miss6)
  })

  it('returns a mirrored one-shot to the mirrored loop', () => {
    const a = animator()
    a.setMirror(true, 0)
    a.setAnim(DonAnim.Miss, 0)
    runClock(a, 0, beatMs * 1.05, 1)
    expect(a.animIndex).toBe(DonAnim.Normal + 26)
  })

  it('keeps the frame when turned round', () => {
    const a = animator()
    runClock(a, 0, normalFrameMs * 3.5, 1)
    const frame = a.animFrame
    expect(frame).toBeGreaterThan(0)
    a.setMirror(true, normalFrameMs * 3.5)
    expect(a.animFrame).toBe(frame)
  })

  it('holds a frozen motion at a point of its loop', () => {
    const a = animator()
    a.setFrozen(true)
    a.setAnimProgress(0.25)
    expect(a.animFrame).toBe(2)
    runClock(a, 0, 5000, 10)
    expect(a.animFrame).toBe(2)
  })

  it('holds the revive face through FUKKATU', () => {
    const a = animator()
    a.setAnim(DonAnim.FukkatuStart, 0)
    expect(a.face).toBe(8)
    runClock(a, 0, 300, 10)
    expect(a.face).toBe(8)
  })
})

describe('DonAnimator: stepped by the clock', () => {
  it('steps once when a motion has just started, wherever the clock is', () => {
    for (const start of [-2000, 0, 3_600_000]) {
      const a = animator(start)
      a.update(start)
      expect(a.animFrame).toBe(1)
      a.update(start + normalFrameMs * 0.5)
      expect(a.animFrame).toBe(1)
      a.update(start + normalFrameMs * 1.01)
      expect(a.animFrame).toBe(2)
    }
  })

  it('makes DON_NORMAL last four beats however often it is updated', () => {
    for (const step of [1, 7, 16.7, 33.3, 100]) {
      const a = animator()
      a.update(0) // the step a motion starts with
      const last = runClock(a, step, beatMs * 4 * 3, step)
      // then a keyframe for each keyframe's time that has gone by, whatever the updates in between
      expect(a.animFrame).toBe((1 + Math.floor(last / normalFrameMs + 1e-9)) % loopFrames)
    }
  })

  it('catches up the frames a slow screen missed', () => {
    const a = animator()
    a.update(0)
    a.update(normalFrameMs * 4.2) // four keyframes went by between two updates
    expect(a.animFrame).toBe(5)
  })

  it('takes one step, not a burst, after a jump of the clock', () => {
    const a = animator()
    a.update(0)
    a.update(60_000)
    expect(a.animFrame).toBe(2)
  })

  it('stands still while the clock does', () => {
    const a = animator()
    a.update(1000)
    const frame = a.animFrame
    for (let i = 0; i < 100; i++) a.update(1000)
    expect(a.animFrame).toBe(frame)
  })

  it('goes on from its frame when the clock goes back', () => {
    const a = animator()
    a.update(60_000)
    const frame = a.animFrame
    a.update(5000) // back: no step, and no waiting for the clock to catch up
    expect(a.animFrame).toBe(frame)
    a.update(5000 + normalFrameMs * 1.01)
    expect(a.animFrame).toBe(frame + 1)
  })

  it('ends a one-shot a beat after it started, however often it is updated', () => {
    for (const step of [1, 16.7, 33.3]) {
      const a = animator(-2000)
      a.setAnim(DonAnim.Combo, -1500)
      let ended = NaN
      for (let t = -1500; t < 0 && Number.isNaN(ended); t += step) {
        a.update(t)
        if (a.isLooping) ended = t + 1500
      }
      // the last keyframe is where it goes back, and an update may come a step late
      expect(ended).toBeGreaterThanOrEqual(beatMs - shotFrameMs * 2)
      expect(ended).toBeLessThanOrEqual(beatMs + step)
    }
  })

  it('does not move at no tempo', () => {
    const a = animator()
    a.bpm = 0
    runClock(a, 0, 5000, 10)
    expect(a.animFrame).toBe(0)
  })
})

describe('DonAnimator: following the chart beat', () => {
  /** One update at a chart time, at the test tempo from beat 0 at time 0. */
  const at = (a: DonAnimator, ms: number) => {
    a.setBeat(ms / beatMs)
    a.update(ms)
  }

  it('shows a loop at the frame of its place in the beat', () => {
    const a = animator()
    at(a, 1) // the beat has to have moved on once
    for (const beat of [0.5, 1, 2, 3.9, 4, 6, 9.99, 400.25]) {
      at(a, beat * beatMs)
      const phase = (beat % 4) / 4
      expect(a.animFrame).toBe(Math.min(Math.trunc(phase * loopFrames), loopFrames - 1))
    }
  })

  it('is at the same frame at the same beat however it got there', () => {
    const played = animator()
    for (let t = 1; t <= 7300; t += 16.7) at(played, t)
    at(played, 7300)
    const jumped = animator()
    at(jumped, 1)
    at(jumped, 7300)
    const fast = animator()
    for (let t = 1; t <= 7300; t += 33.4) at(fast, t) // twice the speed on the same screen
    at(fast, 7300)
    expect(jumped.animFrame).toBe(played.animFrame)
    expect(fast.animFrame).toBe(played.animFrame)
  })

  it('stands still while the beat does', () => {
    const a = animator()
    at(a, 1)
    at(a, 1700)
    const frame = a.animFrame
    for (let i = 0; i < 100; i++) at(a, 1700)
    expect(a.animFrame).toBe(frame)
  })

  it('follows the beat again after going back', () => {
    const a = animator()
    at(a, 1)
    at(a, 9000)
    at(a, 2000) // a seek back: the beat did not move on at this update
    at(a, 2100)
    expect(a.animFrame).toBe(Math.trunc((((2100 / beatMs) % 4) / 4) * loopFrames))
  })

  it('is at its place in the beat at once after a seek, back or forward, and stays there paused', () => {
    const frameAt = (ms: number) => Math.trunc((((ms / beatMs) % 4) / 4) * loopFrames)
    const a = animator()
    for (let t = 1; t <= 9000; t += 16.7) at(a, t)
    for (const to of [2300, 7100, 500]) {
      // what a seek does: the loop set again at the new time, and the clock said to have jumped
      a.setAnim(DonAnim.Normal, to)
      a.forgetBeat()
      at(a, to)
      expect(a.animFrame).toBe(frameAt(to))
      for (let i = 0; i < 10; i++) at(a, to)
      expect(a.animFrame).toBe(frameAt(to))
    }
  })

  it('is at its place in the first beat it is given', () => {
    const a = animator(-2000)
    at(a, -1500) // beat -3: a quarter of the way into a four-beat loop
    expect(a.animFrame).toBe(Math.trunc(0.25 * loopFrames))
  })

  it('follows a beat that is before zero', () => {
    const a = animator(-2000)
    at(a, -2000)
    at(a, -1500) // beat -3: a quarter of the way into a four-beat loop
    expect(a.animFrame).toBe(Math.trunc(0.25 * loopFrames))
  })

  it('goes back to the beat after a one-shot', () => {
    const a = animator()
    at(a, 1)
    a.setAnim(DonAnim.Combo, 1000)
    for (let t = 1000; t <= 1000 + beatMs * 1.2; t += 10) at(a, t)
    expect(a.animIndex).toBe(DonAnim.Normal)
    const beat = (1000 + beatMs * 1.2) / beatMs
    expect(Math.abs(a.animFrame - Math.trunc(((beat % 4) / 4) * loopFrames))).toBeLessThanOrEqual(1)
  })
})

describe('FacePlayer on a chart clock', () => {
  const timeline = timelines.get(46)!

  it('starts over when the clock goes back', () => {
    const player = new FacePlayer(timeline, 10_000)
    player.update(10_700)
    expect(player.face).toBe(0)
    player.update(2000)
    player.update(2100)
    expect(player.face).toBe(4)
    player.update(2700)
    expect(player.face).toBe(0)
  })

  it('shows the same face while the clock stands still', () => {
    const player = new FacePlayer(timeline, 0)
    player.update(300)
    const face = player.face
    for (let i = 0; i < 100; i++) player.update(300)
    expect(player.face).toBe(face)
  })
})
