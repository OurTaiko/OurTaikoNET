// A player's month or year as a report (GET /users/{id}/report): which periods are offered,
// and the report as a picture to keep and share.
import { cardFonts, cardHeight, cardWidth, fitText } from '@sitekit/score-card'

/** The periods the report offers, as the API names them: a month "2026-11" or a year "2026" in UTC. */
export function reportPeriods(now: Date) {
  const year = now.getUTCFullYear()
  const month = now.getUTCMonth()
  const name = (y: number, m: number) => `${y}-${String(m + 1).padStart(2, '0')}`
  return {
    thisMonth: name(year, month),
    lastMonth: month === 0 ? name(year - 1, 11) : name(year, month - 1),
    thisYear: String(year),
    lastYear: String(year - 1),
  }
}
export type ReportChoice = keyof ReturnType<typeof reportPeriods>

/** What the picture says, as text; the drawing only places it. */
export type ReportCard = {
  heading: string
  /** Label and value pairs, in the order drawn. */
  numbers: [string, string][]
  topLabel: string
  /** The blocks played most: the song with its difficulty, and how it went. */
  top: { name: string; detail: string }[]
  site: string
}

export function drawReportCard(canvas: HTMLCanvasElement, card: ReportCard) {
  canvas.width = cardWidth
  canvas.height = cardHeight
  const context = canvas.getContext('2d')
  if (!context) throw new Error('canvas unavailable')
  const ground = context.createLinearGradient(0, 0, cardWidth, cardHeight)
  ground.addColorStop(0, '#8f2f24')
  ground.addColorStop(1, '#2b1a3f')
  context.fillStyle = ground
  context.fillRect(0, 0, cardWidth, cardHeight)
  context.strokeStyle = 'rgba(255,255,255,0.1)'
  context.lineWidth = 46
  context.beginPath()
  context.arc(cardWidth - 150, 150, 210, 0, Math.PI * 2)
  context.stroke()

  const left = 72
  const wide = cardWidth - left * 2
  context.textBaseline = 'alphabetic'
  context.fillStyle = '#ffffff'
  context.font = `800 48px ${cardFonts}`
  context.fillText(fitText(context, card.heading, wide), left, 112)

  const step = wide / Math.max(card.numbers.length, 4)
  card.numbers.forEach(([label, value], index) => {
    const x = left + index * step
    context.fillStyle = 'rgba(255,255,255,0.72)'
    context.font = `500 24px ${cardFonts}`
    context.fillText(label, x, 176)
    context.fillStyle = '#ffffff'
    context.font = `800 60px ${cardFonts}`
    context.fillText(value, x, 240)
  })

  context.fillStyle = 'rgba(255,255,255,0.72)'
  context.font = `600 24px ${cardFonts}`
  context.fillText(card.topLabel, left, 304)
  card.top.forEach((block, index) => {
    const y = 352 + index * 46
    context.fillStyle = '#ffffff'
    context.font = `700 30px ${cardFonts}`
    context.fillText(fitText(context, `${index + 1}. ${block.name}`, wide - 330), left, y)
    context.textAlign = 'right'
    context.fillStyle = 'rgba(255,255,255,0.85)'
    context.font = `600 26px ${cardFonts}`
    context.fillText(block.detail, cardWidth - left, y)
    context.textAlign = 'left'
  })

  context.textAlign = 'right'
  context.fillStyle = 'rgba(255,255,255,0.9)'
  context.font = `800 28px ${cardFonts}`
  context.fillText(card.site, cardWidth - left, cardHeight - 36)
  context.textAlign = 'left'
}
