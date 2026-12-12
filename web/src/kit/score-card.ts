// A play as a picture to keep and share: the song, the difficulty, who played it and how it
// went, drawn here in the browser (no cover: a picture from another address would bar the
// canvas from being saved).
import type { ScoreDetail } from './api/types'
import { accuracy } from './components/score-marks'

export const cardWidth = 1200
export const cardHeight = 630

/** What the card says, as text; the drawing only places it. */
export type ScoreCard = {
  title: string
  subtitle: string
  /** The difficulty with its stars, and the source: "魔王 ★10 · 官方". */
  block: string
  player: string
  score: string
  /** The crown's name, or '' without one. */
  crown: string
  /** 0 none, 1 cleared, 2 full combo, 3 all good: picks the card's colours. */
  crownLevel: number
  /** Label and value pairs, in the order drawn. */
  facts: [string, string][]
  date: string
  site: string
}

export function scoreCard(
  data: ScoreDetail,
  words: {
    title: string
    subtitle: string
    block: string
    crown: string
    labels: { good: string; ok: string; bad: string; combo: string; accuracy: string; rank: string }
    site: string
  },
  locale: string,
): ScoreCard {
  const { score } = data
  const number = (value: number) => value.toLocaleString(locale)
  const percent = accuracy(score)
  const facts: [string, string][] = [
    [words.labels.good, number(score.good)],
    [words.labels.ok, number(score.ok)],
    [words.labels.bad, number(score.bad)],
    [words.labels.combo, number(score.max_combo)],
  ]
  if (percent !== null) facts.push([words.labels.accuracy, `${percent.toFixed(2)}%`])
  // Where it stands, when it is the play the leaderboard shows of the player.
  if (data.rank !== null) facts.push([words.labels.rank, `#${number(data.rank)}`])
  return {
    title: words.title,
    subtitle: words.subtitle,
    block: words.block,
    player: data.player.nickname,
    score: number(score.score),
    crown: words.crown,
    crownLevel: score.ClearStatus,
    facts,
    date: new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(
      new Date(score.submittedAt),
    ),
    site: words.site,
  }
}

// The crown's colours as the game has them: none, silver, gold, rainbow.
const grounds: [string, string][] = [
  ['#3a3f47', '#1f2328'],
  ['#5d6b7c', '#2a3340'],
  ['#b8860b', '#5a3d05'],
  ['#c0407a', '#3b4fa8'],
]
export const cardFonts = '"Noto Sans SC", "Hiragino Sans", "Microsoft YaHei", system-ui, sans-serif'

/** Text cut to a width, with an ellipsis when it does not fit. */
export function fitText(context: CanvasRenderingContext2D, text: string, width: number): string {
  if (context.measureText(text).width <= width) return text
  let cut = text
  while (cut.length > 1 && context.measureText(cut + '…').width > width) cut = cut.slice(0, -1)
  return cut + '…'
}

export function drawScoreCard(canvas: HTMLCanvasElement, card: ScoreCard) {
  canvas.width = cardWidth
  canvas.height = cardHeight
  const context = canvas.getContext('2d')
  if (!context) throw new Error('canvas unavailable')
  const [from, to] = grounds[card.crownLevel] ?? grounds[0]
  const ground = context.createLinearGradient(0, 0, cardWidth, cardHeight)
  ground.addColorStop(0, from)
  ground.addColorStop(1, to)
  context.fillStyle = ground
  context.fillRect(0, 0, cardWidth, cardHeight)
  // The drum's ring, as on a drawn cover.
  context.strokeStyle = 'rgba(255,255,255,0.12)'
  context.lineWidth = 46
  context.beginPath()
  context.arc(cardWidth - 150, 150, 210, 0, Math.PI * 2)
  context.stroke()

  const left = 72
  const wide = cardWidth - left * 2
  context.fillStyle = '#ffffff'
  context.textBaseline = 'alphabetic'
  context.font = `800 60px ${cardFonts}`
  context.fillText(fitText(context, card.title, wide), left, 128)
  context.fillStyle = 'rgba(255,255,255,0.78)'
  context.font = `500 30px ${cardFonts}`
  if (card.subtitle) context.fillText(fitText(context, card.subtitle, wide), left, 176)
  context.font = `700 32px ${cardFonts}`
  context.fillText(fitText(context, card.block, wide), left, 236)

  context.fillStyle = '#ffffff'
  context.font = `800 132px ${cardFonts}`
  context.fillText(card.score, left, 396)
  if (card.crown) {
    const after = left + context.measureText(card.score).width + 32
    context.font = `800 44px ${cardFonts}`
    context.fillText(card.crown, after, 392)
  }

  // The facts in one row, each a small label over its value.
  const step = wide / Math.max(card.facts.length, 4)
  card.facts.forEach(([label, value], index) => {
    const x = left + index * step
    context.fillStyle = 'rgba(255,255,255,0.7)'
    context.font = `500 24px ${cardFonts}`
    context.fillText(label, x, 462)
    context.fillStyle = '#ffffff'
    context.font = `700 38px ${cardFonts}`
    context.fillText(value, x, 508)
  })

  context.fillStyle = 'rgba(255,255,255,0.85)'
  context.font = `600 28px ${cardFonts}`
  context.fillText(fitText(context, `${card.player} · ${card.date}`, wide - 320), left, 582)
  context.textAlign = 'right'
  context.font = `800 30px ${cardFonts}`
  context.fillText(card.site, cardWidth - left, 582)
  context.textAlign = 'left'
}

/** What `draw` puts on a canvas, as a PNG for saving. */
export function cardImage(draw: (canvas: HTMLCanvasElement) => void): Promise<Blob> {
  const canvas = document.createElement('canvas')
  draw(canvas)
  return new Promise((resolve, reject) =>
    canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error('no image'))), 'image/png'),
  )
}

/** The card as a PNG, for saving. */
export const scoreCardImage = (card: ScoreCard) =>
  cardImage((canvas) => drawScoreCard(canvas, card))
