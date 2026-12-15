import { danNames } from '@sitekit/dan-names'

export const danName = (index: number) => danNames[index] ?? '—'
// The game offers 五級 (6) .. 達人 (24); 0–5 exist in the numbering only.
export const danFirst = 6
export const offeredDans = danNames
  .map((name, index) => ({ name, index }))
  .filter((d) => d.index >= danFirst)

// verdict 1–3 red pass, 4–6 gold; within each, plain, full combo, all good.
const verdictKeys = [
  'dans.verdict.failed',
  'dans.verdict.red',
  'dans.verdict.redFullCombo',
  'dans.verdict.redAllGood',
  'dans.verdict.gold',
  'dans.verdict.goldFullCombo',
  'dans.verdict.goldAllGood',
] as const
export const verdictKey = (verdict: number) =>
  verdictKeys[verdict >= 1 && verdict <= 6 ? verdict : 0]

export { titleName } from '@sitekit/title-name'
