// The events of every song source, for the pages that belong to none (/events, /events/{id},
// /manage/events). An event is of one source and is read from it; its ID is its own across
// the site.
import { useQueries } from '@tanstack/react-query'
import { api } from '@players/api/client'
import { sourceApi } from '@players/components/song-tile'
import type { SiteEvent } from '@sitekit/api/types'
import { eventPhase } from '@sitekit/events'
import { queryClient } from '@sitekit/query/client'
import { sources, type SourceId } from '@sitekit/source'

/** An event with the source it is of. */
export type SourceEvent = SiteEvent & { source: SourceId }

/** Who manages a source holds its events. */
export const eventManagerOf: Record<SourceId, string> = {
  fanmade: 'FANMADE_MANAGER',
  official: 'OFFICIAL_MANAGER',
}

/** The same key the source's own pages read its events under, so both see one answer. */
export const eventsKey = (source: SourceId) => [source, 'events'] as const
export const eventsAddress = (source: SourceId) => `${sourceApi(source)}/events`
export const eventAddress = (source: SourceId, id: string) =>
  `${eventsAddress(source)}/${encodeURIComponent(id)}`

/** Reads every source's events anew, after a manager changed one. */
export const refreshEvents = () =>
  Promise.all(
    sources.map((source) => queryClient.invalidateQueries({ queryKey: eventsKey(source.id) })),
  )

const phaseOrder = { open: 0, upcoming: 1, ended: 2 }

/** Those taking charts first, then those to come, then those over; the later the earlier. */
export function orderEvents(events: SourceEvent[], now = Date.now()): SourceEvent[] {
  const time = (value: string | null) => (value ? new Date(value).getTime() : 0)
  return [...events].sort(
    (a, b) =>
      phaseOrder[eventPhase(a, now)] - phaseOrder[eventPhase(b, now)] ||
      time(b.startsAt) - time(a.startsAt) ||
      a.id.localeCompare(b.id),
  )
}

/**
 * Every source's events as the viewer finds them. A source that cannot be read leaves the
 * other's showing; `error` is told only when none could be.
 */
export function useAllEvents() {
  const answers = useQueries({
    queries: sources.map((source) => ({
      queryKey: eventsKey(source.id),
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        api<{ items: SiteEvent[] }>(eventsAddress(source.id), { signal }).then(
          (page) => page.items,
        ),
      staleTime: 0,
    })),
  })
  const read = answers.filter((answer) => answer.data)
  const events = answers.flatMap((answer, i) =>
    (answer.data ?? []).map((event): SourceEvent => ({ ...event, source: sources[i].id })),
  )
  return {
    events: read.length ? orderEvents(events) : null,
    loading: answers.some((answer) => answer.isPending),
    error: read.length ? '' : (answers.find((answer) => answer.error)?.error?.message ?? ''),
    checking: answers.some((answer) => answer.isFetching),
    recheck: () => void Promise.all(answers.map((answer) => answer.refetch())),
  }
}

/** A time as a datetime-local input has it, in the browser's zone; '' for none. */
export function toLocalInput(value: string | null): string {
  if (!value) return ''
  const at = new Date(value)
  const two = (n: number) => String(n).padStart(2, '0')
  return `${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}T${two(at.getHours())}:${two(at.getMinutes())}`
}

/** What a datetime-local input holds as the server takes it; null for none or nonsense. */
export function fromLocalInput(value: string): string | null {
  if (!value) return null
  const at = new Date(value)
  return Number.isNaN(at.getTime()) ? null : at.toISOString()
}

/** The entries of an event as a CSV file's text, for its holders. */
export function entriesCsv(
  rows: {
    chart: string
    chartId: string
    player: string
    playerId: string
    uid: string
    at: string
  }[],
): string {
  // A name a player wrote must not be read as a formula by the spreadsheet that opens the file.
  const plain = (value: string) => (/^[=+\-@\t\r]/.test(value) ? `'${value}` : value)
  const cell = (value: string) => `"${plain(value).replaceAll('"', '""')}"`
  const lines = [
    ['chart', 'chart_id', 'player', 'player_id', 'bilibili_uid', 'entered_at'],
    ...rows.map((row) => [row.chart, row.chartId, row.player, row.playerId, row.uid, row.at]),
  ]
  return lines.map((line) => line.map(cell).join(',')).join('\r\n') + '\r\n'
}
