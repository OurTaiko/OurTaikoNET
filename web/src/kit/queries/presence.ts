// Whether players are online and what they are doing, as the server lets the viewer see it
// (GET /presence), and how many are online (GET /presence/summary). The pages ask of one
// player at a time; the questions of one moment go to the server together.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { SITE_API_ROOT, sourceApi } from '../api/config'
import type { ChartBase } from '../api/types'
import type { SourceId } from '../source'

export type PresenceClient = 'game' | 'web'
export type PresenceActivity =
  | 'menu'
  | 'song_select'
  | 'playing'
  | 'result'
  | 'dan'
  | 'battle'
  | 'story'
  | 'multi_room'
  | 'remote_room'
  | 'world_lobby'
  | 'browsing'
  | 'viewing_chart'
  | 'editing'
export type PresenceMode = 'single' | 'double' | 'practice' | 'ghost' | 'multi' | 'remote'

/**
 * One player's presence. A player the viewer may not see the presence of is as one who is
 * away and was never seen: online false, and nothing else.
 */
export type Presence = {
  userId: string
  online: boolean
  client?: PresenceClient
  activity?: PresenceActivity
  source?: SourceId
  /** As the player's client named it: the chart may not exist, or not be the viewer's to see. */
  chartId?: string
  danId?: string
  course?: string
  mode?: PresenceMode
  since?: string
  lastSeenAt?: string
}
export type PresenceSummary = { online: number; game: number; web: number }

/** How many players one question may be about (the server's presence.MaxAsked). */
export const maxAsked = 100

const root = `${SITE_API_ROOT}/presence`
export const presenceAddresses = {
  of: (ids: string[]) => `${root}?ids=${ids.map(encodeURIComponent).join(',')}`,
  summary: `${root}/summary`,
}

type Ask = (ids: string[]) => Promise<Presence[]>

/**
 * Gathers the players asked about within `wait` milliseconds into questions of at most
 * maxAsked, and gives each asker their player's answer. A player the answer leaves out is
 * taken as away.
 */
export function gathering(ask: Ask, wait = 10) {
  let waiting = new Map<
    string,
    { resolve: (p: Presence) => void; reject: (e: unknown) => void }[]
  >()
  let timer: ReturnType<typeof setTimeout> | undefined
  const send = () => {
    timer = undefined
    const asked = waiting
    waiting = new Map()
    const ids = [...asked.keys()]
    for (let from = 0; from < ids.length; from += maxAsked) {
      const some = ids.slice(from, from + maxAsked)
      ask(some).then(
        (players) => {
          const found = new Map(players.map((player) => [player.userId, player]))
          for (const id of some)
            for (const asker of asked.get(id) ?? [])
              asker.resolve(found.get(id) ?? { userId: id, online: false })
        },
        (error: unknown) => {
          for (const id of some) for (const asker of asked.get(id) ?? []) asker.reject(error)
        },
      )
    }
  }
  return (id: string) =>
    new Promise<Presence>((resolve, reject) => {
      waiting.set(id, [...(waiting.get(id) ?? []), { resolve, reject }])
      timer ??= setTimeout(send, wait)
    })
}

const askOf = gathering((ids) =>
  api<{ players: Presence[] }>(presenceAddresses.of(ids)).then((answer) => answer.players),
)

// A presence is true for a moment: it is asked again each minute while a page that shows it
// is itself shown (react-query asks nothing for a hidden page), as the bell does.
const again = 60_000

export const presenceKeys = {
  all: () => ['presence'] as const,
  of: (id: string) => [...presenceKeys.all(), 'of', id] as const,
  summary: () => [...presenceKeys.all(), 'summary'] as const,
  chart: (source: SourceId, id: string) => [...presenceKeys.all(), 'chart', source, id] as const,
}

export const presenceQueries = {
  of: (id: string) =>
    queryOptions({
      queryKey: presenceKeys.of(id),
      queryFn: () => askOf(id),
      staleTime: again / 2,
      refetchInterval: again,
      retry: false,
    }),
  summary: queryOptions({
    queryKey: presenceKeys.summary(),
    queryFn: ({ signal }) => api<PresenceSummary>(presenceAddresses.summary, { signal }),
    staleTime: again / 2,
    refetchInterval: again,
    retry: false,
  }),
  /**
   * The chart a presence names, for its title. The server does not check what a client names:
   * one that does not exist, or is not the viewer's to see, is simply not named on the page.
   */
  chart: (source: SourceId, id: string) =>
    queryOptions({
      queryKey: presenceKeys.chart(source, id),
      queryFn: ({ signal }) =>
        api<ChartBase>(`${sourceApi(source)}/charts/${encodeURIComponent(id)}?by=id`, { signal }),
      staleTime: 5 * 60_000,
      retry: false,
    }),
}
