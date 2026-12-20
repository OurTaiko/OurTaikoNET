import { Matrix4 } from 'three'
import { FacePlayer, type FaceTimeline } from './face'

// The motions of animations.glb, in its order (YataiDON's AnimIndex). The second half are the same
// motions for a Don facing the other way; the animator picks them itself when mirrored.
export const donMotionNames = [
  'BalloonFailure',
  'BalloonLoop',
  'BalloonNoBeat',
  'BalloonSuccess',
  'Bind',
  'Combo',
  'EntryIn',
  'EntryLoop',
  'FukkatuLoop',
  'FukkatuStart',
  'FullCombo',
  'FullGage',
  'GeneralJump',
  'GeneralLoop',
  'Miss',
  'Miss6',
  'MissNormal',
  'NormDown',
  'NormLoop',
  'NormUp',
  'Normal',
  'Sabi',
  'SabiStart',
  'SelectLoop',
  'SelectPanelDown',
  'SelectPanelUp',
] as const

export type DonMotionName = (typeof donMotionNames)[number]

export const DonAnim = Object.fromEntries(donMotionNames.map((name, i) => [name, i])) as {
  readonly [K in DonMotionName]: number
}
export const mirrorOffset = 26
export const miss6Mirror = 40
export const missMirror = 41

// Which face timeline each motion starts (YataiDON FACE_ANIM_IDS), and the revive face.
const faceAnimIds = [
  13, 14, 15, 16, 65, 17, 22, 19, 30, 29, 23, 24, 25, 26, 40, 40, 42, 43, 44, 45, 46, 58, 59, 62,
  60, 18, 13, 14, 15, 16, 64, 17, 22, 21, 36, 35, 23, 24, 25, 26, 40, 40, 42, 43, 44, 45, 46, 58,
  59, 62, 61, 20,
]
const fukkatuFace = 8

// The motion a (possibly mirrored) index is. In the mirrored half miss6 comes before miss (the
// glb's names sort that way), so 40 is DON_MISS6 and 41 DON_MISS; YataiDON's base_anim (index % 26)
// has them the wrong way round.
export function baseAnim(index: number): number {
  if (index === miss6Mirror) return DonAnim.Miss6
  if (index === missMirror) return DonAnim.Miss
  return index % mirrorOffset
}

// What the animator needs of the motions: their names and lengths.
export type MotionInfo = {
  readonly names: readonly string[]
  readonly frameCounts: readonly number[]
}

// The Don's tempo when nothing sets one (the game's Chara3D.Bpm default): its motions and an
// .otanim puchichara (otanimBpm) play as authored at it.
export const donRestBpm = 100

// YataiDON's Chara3D motion and face logic (the game's Chara3D SetAnim / Update / SetBeat /
// SetMirror / SetFrozen / SetAnimProgress / ApplyFace), without the drawing. Times are in
// milliseconds on whatever clock the caller has: the page's, or a chart player's, which starts
// before zero, stands still (a pause), goes back (a seek) and runs at any speed.
export class DonAnimator {
  readonly motions: MotionInfo
  readonly faceTimelines: Map<number, FaceTimeline>
  readonly faceCount: number
  bpm = donRestBpm
  mirrored = false
  animIndex: number = DonAnim.Normal
  animFrame = 0
  face = -1
  private prevAnimIndex: number = DonAnim.Normal
  private looping = true
  private frozen = false
  // The time the running motion's frame is of; -Infinity: a motion just set, which steps at the
  // next update. (The game says 0 for that, which a clock always far past its zero reads the same;
  // a chart player's clock starts before zero.)
  private lastFrameMs = -Infinity
  // -Infinity: no beat yet, or forgotten, so that the next one counts as having moved on
  private beat = -Infinity
  private beatAdvanced = false
  private facePlayer: FacePlayer | null = null

  constructor(
    motions: MotionInfo,
    faceTimelines: Map<number, FaceTimeline>,
    faceCount: number,
    now: number,
  ) {
    this.motions = motions
    this.faceTimelines = faceTimelines
    this.faceCount = faceCount
    this.applyFace(0)
    this.setAnim(DonAnim.Normal, now)
  }

  get count(): number {
    return this.motions.names.length
  }

  animName(index: number): string {
    return index >= 0 && index < this.count ? this.motions.names[index] : ''
  }

  // Whether the running motion loops (a one-shot goes back to the loop it interrupted when it ends).
  get isLooping(): boolean {
    return this.looping
  }

  // The frame of the running motion to draw.
  get poseFrame(): number {
    return Math.min(this.animFrame, (this.motions.frameCounts[this.animIndex] ?? 1) - 1)
  }

  applyFace(face: number): void {
    if (face < 0 || face >= this.faceCount) return
    this.face = face
  }

  // YataiDON Chara3D::set_anim. Loops (and the motions that hold) become what a one-shot returns
  // to when it ends; ENTRY_IN and FUKKATU_START queue their loop first.
  setAnim(anim: number, now: number): void {
    const b = baseAnim(anim)
    if (b === DonAnim.EntryIn) this.setAnim(DonAnim.EntryLoop, now)
    else if (b === DonAnim.FukkatuStart) this.setAnim(DonAnim.FukkatuLoop, now)
    let i = b + (this.mirrored ? mirrorOffset : 0)
    if (this.mirrored && (b === DonAnim.Miss || b === DonAnim.Miss6))
      i = miss6Mirror + missMirror - i
    if (i >= 0 && i < this.count) {
      if (
        b === DonAnim.Normal ||
        b === DonAnim.Sabi ||
        b === DonAnim.BalloonNoBeat ||
        b === DonAnim.Miss6 ||
        this.animName(i).includes('loop')
      )
        this.looping = true
      else {
        // not while chaining one-shots, or one would return to itself
        if (this.looping) this.prevAnimIndex = this.animIndex
        this.looping = false
      }
      this.animIndex = i
      this.animFrame = 0
      this.lastFrameMs = -Infinity
    }
    if (b === DonAnim.FukkatuLoop || b === DonAnim.FukkatuStart) {
      // the revive sequence holds one face instead of running a face animation
      this.facePlayer = null
      this.applyFace(fukkatuFace)
    } else {
      const timeline =
        i >= 0 && i < faceAnimIds.length ? this.faceTimelines.get(faceAnimIds[i]) : undefined
      if (timeline) {
        this.facePlayer = new FacePlayer(timeline, now)
        this.applyFace(this.facePlayer.face)
      }
    }
  }

  // Turns the Don round, keeping the running motion's place.
  setMirror(value: boolean, now: number): void {
    if (this.mirrored === value) return
    this.mirrored = value
    const frame = this.animFrame
    const frameMs = this.lastFrameMs
    this.setAnim(this.animIndex, now)
    this.animFrame = frame
    this.lastFrameMs = frameMs
  }

  setFrozen(value: boolean): void {
    if (this.frozen === value) return
    this.frozen = value
    if (!value) this.lastFrameMs = -Infinity
  }

  // Holds the running motion at a point of its loop (0..1, wrapped).
  setAnimProgress(progress: number): void {
    if (this.animIndex < 0 || this.animIndex >= this.count) return
    const loopFrames = this.motions.frameCounts[this.animIndex] - 1
    if (loopFrames <= 0) return
    const cycle = progress - Math.floor(progress)
    this.animFrame = Math.min(loopFrames - 1, Math.trunc(cycle * loopFrames))
  }

  // The chart's beat at this update (the game's Chara3D.SetBeat, YataiDON set_beat): while it
  // moves on, a looping motion follows the beat instead of the clock. Once before each update.
  setBeat(chartBeat: number): void {
    this.beatAdvanced = chartBeat > this.beat
    this.beat = chartBeat
  }

  // The clock was set somewhere else (a seek): whatever beat comes next, a loop is put at its
  // place in it, as if the play had been played up to there. (Not the game's, whose clock only
  // runs on; without this a seek back would leave a loop at its first frame until the play runs.)
  forgetBeat(): void {
    this.beat = -Infinity
  }

  // The game's Chara3D.Update (YataiDON Chara3D::update, as the game has it now). A loop lasts a
  // beat (DON_NORMAL four, DON_NORM_LOOP two, DON_SABI eight, the balloon loop half, the entry and
  // select loops a little less). While the chart's beat moves on, a loop shows the frame of its
  // place in the beat; otherwise frames are stepped by the clock, as many as the time since the
  // last one holds, so the pace does not depend on how often this is called. A one-shot lasts a
  // beat of the clock and then goes back.
  update(currentMs: number, now: number = currentMs): void {
    // the clock went back (a seek): the motion goes on from the frame it is at
    if (currentMs < this.lastFrameMs) this.lastFrameMs = currentMs
    if (!this.frozen && this.animIndex >= 0 && this.animIndex < this.count && this.bpm > 0) {
      const kf = this.motions.frameCounts[this.animIndex]
      if (kf > 0) {
        let msPerBeat = 60000 / this.bpm
        const b = baseAnim(this.animIndex)
        if (b === DonAnim.Normal) msPerBeat *= 4
        else if (b === DonAnim.NormLoop) msPerBeat *= 2
        else if (b === DonAnim.Sabi) msPerBeat *= 8
        if (b === DonAnim.EntryLoop || b === DonAnim.SelectLoop) msPerBeat /= 1.2
        if (b === DonAnim.BalloonLoop) msPerBeat /= 2
        const loopFrames = kf - 1
        if (loopFrames <= 0) {
          if (currentMs - this.lastFrameMs >= msPerBeat && !this.looping) {
            this.setAnim(this.prevAnimIndex, now)
            this.looping = true
          }
        } else if (this.looping && this.beatAdvanced) {
          const beatsPerLoop = (msPerBeat * this.bpm) / 60000
          let phase = this.beat % beatsPerLoop
          if (phase < 0) phase += beatsPerLoop
          this.animFrame = Math.min(Math.trunc((phase / beatsPerLoop) * loopFrames), loopFrames - 1)
          this.lastFrameMs = currentMs
        } else {
          const msPerFrame = msPerBeat / loopFrames
          let steps = Math.trunc((currentMs - this.lastFrameMs) / msPerFrame)
          if (steps > loopFrames * 2) {
            // a motion just started (or the clock jumped): one frame, not a burst
            steps = 1
            this.lastFrameMs = currentMs - msPerFrame
          }
          for (let i = 0; i < steps; i++) {
            this.lastFrameMs += msPerFrame
            this.animFrame = (this.animFrame + 1) % loopFrames
            if (!this.looping && this.animFrame === loopFrames - 1) {
              this.setAnim(this.prevAnimIndex, now)
              this.looping = true
              break
            }
          }
        }
      }
    }
    if (this.facePlayer) {
      this.facePlayer.update(now)
      if (this.facePlayer.face !== this.face) this.applyFace(this.facePlayer.face)
    }
  }
}

// ---- look ----

export type Rgb = [number, number, number]

export function parseHexColor(value: string): Rgb {
  const m = /^#?([0-9a-f]{6})$/i.exec(value.trim())
  if (!m) return [255, 255, 255]
  const n = parseInt(m[1], 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

// YataiDON recolor_texture: on the recolourable textures, reddish texels take the body colour,
// greenish the face colour and bluish the rim; greys and near-blacks stay. RGBA bytes, in place.
export function recolorPixels(
  pixels: Uint8Array | Uint8ClampedArray,
  body: Rgb,
  face: Rgb,
  rim: Rgb,
): void {
  for (let i = 0; i < pixels.length; i += 4) {
    const r = pixels[i]
    const g = pixels[i + 1]
    const b = pixels[i + 2]
    const strongest = Math.max(r, g, b)
    const weakest = Math.min(r, g, b)
    if (strongest <= 0.05 * 255 || strongest - weakest <= 0.08 * 255) continue
    const o = b > r && b >= g ? rim : g > r && g > b ? face : body
    pixels[i] = o[0]
    pixels[i + 1] = o[1]
    pixels[i + 2] = o[2]
  }
}

// ---- placement ----

// YataiDON Chara3DConfig defaults: the Don's size in 720-line pixels a metre and its turn in degrees.
export const scale720 = 650
export const rotX = 181.25
export const rotY = 27.5
export const rotZ = 0

// YataiDON rotation_xyz (angles in radians, negated as it does), in raylib's layout.
export function rotationXyz(ax: number, ay: number, az: number): Matrix4 {
  const cx = Math.cos(-ax)
  const sx = Math.sin(-ax)
  const cy = Math.cos(-ay)
  const sy = Math.sin(-ay)
  const cz = Math.cos(-az)
  const sz = Math.sin(-az)
  // Matrix4.set takes rows.
  return new Matrix4().set(
    cz * cy,
    sz * cy,
    -sy,
    0,
    cz * sy * sx - sz * cx,
    sz * sy * sx + cz * cx,
    cy * sx,
    0,
    cz * sy * cx + sz * sx,
    sz * sy * cx - cz * sx,
    cy * cx,
    0,
    0,
    0,
    0,
    1,
  )
}

// The Don's transform onto a 2D area (y down) where it stands at (x, y), `size` units a metre.
export function modelMatrix(x: number, y: number, size: number, mirrored: boolean): Matrix4 {
  const deg = Math.PI / 180
  const rot = rotationXyz(rotX * deg, (mirrored ? -rotY : rotY) * deg, rotZ * deg)
  return new Matrix4()
    .makeTranslation(x, y, 400)
    .multiply(new Matrix4().makeScale(size, size, size))
    .multiply(rot)
}
