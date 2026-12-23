import type { Nameplate } from 'otview'
import type { Seat } from './api/types'
import { plateFrame } from './components/nameplate-art'
import {
  itemIconLeft,
  loadItem,
  loadSet,
  plateSpecs,
  plateState,
  plateTextRow,
  rankPicture,
  textLift,
  titleRoom,
  type PlateRow,
  type TitleLayers,
} from './nameplate-layers'
import {
  animated,
  drawPlateLayers,
  readDrawLayers,
  still,
  type DrawLayer,
} from './nameplate-renderer'

// The nameplate on the chart player's lane, drawn into one canvas that the player shows in its
// picture (otview's Nameplate), so that it is in a video made of the picture too. It is the plate
// NameplateArt shows on the site's pages, drawn the same way: the pictures under the title's
// name, the title's name, the pictures over it, the player's name; the text in the layout's boxes
// and in the site's bold type. What moves on it (a title's effect) is drawn at the time the player
// gives, the chart's, and stands still while the play does.

export type LanePlateLook = {
  name: string
  title: { name: string; layers: TitleLayers } | null
  dan: { index: number; gold: boolean; combo: number } | null
}

const PLATE_W = 408

type Text = { row: PlateRow; text: string; room: number }

export class LanePlate implements Nameplate {
  readonly canvas = document.createElement('canvas')
  readonly bounds = plateFrame
  // The pictures under the title's name and over it, each drawn into a canvas of its own first.
  private readonly under = document.createElement('canvas')
  private readonly over = document.createElement('canvas')
  private layers: [DrawLayer[], DrawLayer[]] | null = null
  private title: Text | null = null
  private name: Text | null = null
  private loaded = false
  private drawnAt = NaN
  private changed = true
  private gone = false

  /**
   * `family`: the site's font-family, as the page around the player is written in. `seat`: whose
   * lane it is on, which its badge says.
   */
  constructor(
    private readonly look: LanePlateLook,
    private readonly family: string,
    private readonly seat: Seat = 1,
  ) {
    void this.load()
  }

  get ready(): boolean {
    return this.loaded
  }

  resize(width: number, height: number): void {
    for (const canvas of [this.canvas, this.under, this.over]) {
      if (canvas.width === width && canvas.height === height) continue
      canvas.width = width
      canvas.height = height
      this.changed = true
    }
  }

  draw(at: number): boolean {
    if (!this.loaded || this.canvas.width === 0) return false
    const layers = this.layers
    const moves = !!layers && (animated(layers[0]) || animated(layers[1])) && !still()
    const seconds = moves ? Math.max(at, 0) : 0
    if (!this.changed && seconds === this.drawnAt) return false
    this.changed = false
    this.drawnAt = seconds
    const context = this.canvas.getContext('2d')
    if (!context) return false
    context.setTransform(1, 0, 0, 1, 0, 0)
    context.clearRect(0, 0, this.canvas.width, this.canvas.height)
    // Without WebGL 2 the plate is its text alone, as on the site's pages.
    if (layers && drawPlateLayers(this.under, layers[0], seconds, [...this.bounds])) {
      context.drawImage(this.under, 0, 0)
    }
    if (this.title) this.write(context, this.title, { fill: '#000', even: true })
    if (layers && drawPlateLayers(this.over, layers[1], seconds, [...this.bounds])) {
      context.drawImage(this.over, 0, 0)
    }
    if (this.name) this.write(context, this.name, { fill: '#fff', even: false })
    return true
  }

  /** It is no longer wanted: what is still loading is let go of. */
  dispose(): void {
    this.gone = true
  }

  private async load(): Promise<void> {
    const { look, seat } = this
    const hasTitle = !!look.title
    const hasDan = !!look.dan
    const set = await loadSet().catch(() => null)
    const rows = set?.layout.states[plateState(hasTitle, hasDan, seat)] ?? null
    let iconLeft: number | null = null
    if (set && rows) {
      const rank = look.dan ? rankPicture(look.dan.index, look.dan.gold, look.dan.combo) : null
      const { under, over } = plateSpecs(rows, look.title?.layers ?? null, `${seat}p`, rank)
      const icon = look.title?.layers.icon
      const [below, above, left] = await Promise.all([
        readDrawLayers(set, under),
        readDrawLayers(set, over),
        icon ? loadItem(set, icon).then(itemIconLeft, () => null) : null,
      ])
      this.layers = [below, above]
      iconLeft = left
    }
    const titleRow = plateTextRow(rows, 'text_title', hasTitle, hasDan)
    const nameRow = plateTextRow(rows, 'text_name', hasTitle, hasDan)
    const titleWidth = titleRow.width ?? 190
    this.title = look.title
      ? {
          row: titleRow,
          text: look.title.name,
          room: titleRoom(titleRow.x ?? 0, titleWidth, iconLeft) / titleWidth,
        }
      : null
    this.name = { row: nameRow, text: look.name, room: 1 }
    // A canvas keeps what was written in it: the type has to be there before anything is.
    const sample = look.name + (look.title?.name ?? '')
    await Promise.all(
      [titleRow, nameRow].map((row) =>
        document.fonts.load(this.font(row.size ?? 24), sample).catch(() => undefined),
      ),
    )
    if (this.gone) return
    this.loaded = true
    this.changed = true
  }

  private font(size: number): string {
    return `bold ${size}px ${this.family}`
  }

  /**
   * Text as NameplateArt's Squeezed writes it: centred in its box at the row's height less its
   * lift, 2 pixels between letters, and when wider than the room it has, squeezed to it,
   * evenly (a title) or only across (a name, which also has its black edge under the fill).
   */
  private write(
    context: CanvasRenderingContext2D,
    { row, text, room }: Text,
    { fill, even }: { fill: string; even: boolean },
  ): void {
    const size = row.size ?? 24
    const width = row.width ?? 190
    const scale = this.canvas.width / PLATE_W
    const [x0, y0] = this.bounds
    context.save()
    context.setTransform(scale, 0, 0, scale, -x0 * scale, -y0 * scale)
    context.font = this.font(size)
    context.letterSpacing = '2px'
    context.textAlign = 'center'
    context.textBaseline = 'alphabetic'
    const measured = context.measureText(text)
    const squeeze = measured.width > 0 ? Math.min(1, (width * room) / measured.width) : 1
    // The line is one font size high and centred on the row's height, its baseline where CSS
    // puts it in such a line: the font's ascent and descent shared out evenly about the middle.
    const middle = (row.y ?? 0) - textLift(size)
    const baseline = middle + (measured.fontBoundingBoxAscent - measured.fontBoundingBoxDescent) / 2
    context.translate(row.x ?? 0, even ? middle : baseline)
    context.scale(squeeze, even ? squeeze : 1)
    const y = even ? baseline - middle : 0
    const stroke = row.stroke ?? (even ? 0 : 3)
    if (!even && stroke > 0) {
      context.lineWidth = 2 * stroke
      context.lineJoin = 'round'
      context.strokeStyle = '#000'
      context.strokeText(text, 0, y)
    }
    context.fillStyle = fill
    context.fillText(text, 0, y)
    context.restore()
  }
}
