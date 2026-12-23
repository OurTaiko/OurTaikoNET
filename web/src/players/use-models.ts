import { useQuery } from '@tanstack/react-query'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import { playerQueries } from '@players/queries'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
import { forgetPlayerModels } from '@sitekit/player-model'

/** The signed-in player's models with the one they use, and what is done to them. */
export function useMyModels() {
  const { user, csrfToken } = useSession()
  const { busy, run } = useRun()
  const { data, error } = useQuery({ ...playerQueries.myModels(), enabled: !!user })
  /** Does something on the server; who strikes in whose plays may be another afterwards. */
  const change = async (work: () => Promise<unknown>, quiet = false) => {
    const failure = await run(work, undefined, quiet)
    if (!failure) await forgetPlayerModels()
    return failure
  }
  /** Has a model strike in the player's plays; null for the person who comes with the player. */
  const choose = (hash: string | null) =>
    void change(() => api(endpoints.chosenPlayerModel, jsonRequest('PUT', { hash }, csrfToken)))
  // What was read before stays on show when reading it again fails.
  return {
    mine: user ? data : undefined,
    error: data ? '' : (error?.message ?? ''),
    busy,
    change,
    choose,
  }
}
