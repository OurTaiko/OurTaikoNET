import type { ScoreRow } from './api/types'

type RecentGroup = { latest: ScoreRow; earlier: ScoreRow[]; peak: number }

/** The first page is newest first. A later occurrence still counts even after `most` groups. */
export function groupRecentPlays(rows: readonly ScoreRow[], most = 6) {
  const groups = new Map<string, RecentGroup>()
  for (const row of rows) {
    // Replacing files may reuse the block id. There is no hash to tell old versions
    // apart in this response, so keep each of those plays separate.
    const key =
      row.isLatest && (row.difficultyId ?? 0) > 0 && Number.isSafeInteger(row.difficultyId)
        ? JSON.stringify([row.source, row.songId, row.difficultyId, row.course, row.side])
        : JSON.stringify([row.source, row.id])
    const group = groups.get(key)
    if (group) {
      group.earlier.push(row)
      group.peak = Math.max(group.peak, row.score)
    } else if (groups.size < most) {
      groups.set(key, { latest: row, earlier: [], peak: row.score })
    }
  }
  return [...groups.values()]
}
