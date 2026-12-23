// What the song source being shown says of single plays: a play with where it stands, its
// recording, and the player's other plays of the same block. The keys sit under the charts', so
// a change to a chart (its files replaced, the chart deleted) makes them stale with it.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { endpoints } from '../api/endpoints'
import type { ScoreDetail, ScoreReplay, UserScores } from '../api/types'
import { chartKeys } from './charts'

// How long a recording waits for the one made together with it before it is shown alone.
const PARTNER_REPLAY_MS = 5000

export const scoreKeys = {
  all: () => [...chartKeys.all(), 'score'] as const,
  detail: (id: string) => [...scoreKeys.all(), id] as const,
  replay: (id: string) => [...scoreKeys.all(), id, 'replay'] as const,
  ofBlock: (userId: string, difficultyId: number) =>
    [...scoreKeys.all(), 'block', userId, difficultyId] as const,
  bestOfBlock: (userId: string, difficultyId: number) =>
    [...scoreKeys.all(), 'block', userId, difficultyId, 'best'] as const,
}

export const scoreQueries = {
  detail: (id: string) => {
    const address = endpoints.score(id)
    return queryOptions({
      queryKey: scoreKeys.detail(id),
      queryFn: ({ signal }) => api<ScoreDetail>(address, { signal }),
      // A rank moves as others play.
      refetchOnMount: 'always',
    })
  },
  /** The recording: large, and the same for as long as the play is there. */
  replay: (id: string) => {
    const address = endpoints.scoreReplay(id)
    return queryOptions({
      queryKey: scoreKeys.replay(id),
      queryFn: ({ signal }) => api<ScoreReplay>(address, { signal }),
      staleTime: Infinity,
    })
  },
  /**
   * The recording made together with the one being watched, which waits for it: asked once and
   * not for long, and not again later, which would open what is playing anew.
   */
  partnerReplay: (id: string) => {
    const address = endpoints.scoreReplay(id)
    return queryOptions({
      queryKey: scoreKeys.replay(id),
      queryFn: ({ signal }) =>
        api<ScoreReplay>(address, {
          signal: AbortSignal.any([signal, AbortSignal.timeout(PARTNER_REPLAY_MS)]),
        }),
      staleTime: Infinity,
      retry: false,
      refetchOnWindowFocus: false,
      refetchOnReconnect: false,
    })
  },
  /** Every play of one player on one block, newest first (the first 50). */
  ofBlock: (userId: string, difficultyId: number) => {
    const address = endpoints.userScores(userId, { view: 'all', difficultyId })
    return queryOptions({
      queryKey: scoreKeys.ofBlock(userId, difficultyId),
      queryFn: ({ signal }) => api<UserScores>(address, { signal }),
    })
  },
  /** One player's best play of one block, with its best crown and play count; no row when unplayed. */
  bestOfBlock: (userId: string, difficultyId: number) => {
    const address = endpoints.userScores(userId, { view: 'best', difficultyId })
    return queryOptions({
      queryKey: scoreKeys.bestOfBlock(userId, difficultyId),
      queryFn: ({ signal }) => api<UserScores>(address, { signal }),
      // The player may have just played it in the browser or the game.
      refetchOnMount: 'always',
    })
  },
}
