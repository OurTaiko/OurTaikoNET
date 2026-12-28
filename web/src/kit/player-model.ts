import { queryOptions } from '@tanstack/react-query'
import type { RemoteFile } from 'otview'
import { api } from './api/client'
import { SITE_API_ROOT } from './api/config'
import { queryClient } from './query/client'

/**
 * A person who strikes the drum in the virtual hands of a recorded play, uploaded by a player.
 * Whoever chose none is played by the one who comes with the chart player.
 */
export type PlayerModel = {
  /** SHA-256 of the file: the ID of this version of the model, and what a player chooses. */
  hash: string
  /** The model's ID, the same for all its versions. */
  id: string
  /** The .glb under the distribution root. */
  path: string
  size: number
  /** A picture of it under the distribution root; empty when there is none yet. */
  thumbnailPath: string
  name: string
  description: string
  visibility: 'private' | 'public'
  creatorId: string
  /** Empty when the site never saw them. */
  creatorName: string
  /** How many players use it now, in any version. */
  users: number
  createdAt: string
  publishedAt: string | null
  version: number
  /** The model's newest version; whoever uses one before it keeps that until they choose anew. */
  latestVersion: number
  /** When this version was added; null for the first. */
  updatedAt: string | null
}

/** What it takes to fetch a model's file, and its picture. */
export type ModelFile = Pick<PlayerModel, 'path' | 'size' | 'hash' | 'thumbnailPath'>

const key = ['player-model'] as const

/** Who strikes in a player's plays; null for the one who comes with the chart player. */
export const playerModelQuery = (userId: string) =>
  queryOptions({
    queryKey: [...key, userId],
    queryFn: async ({ signal }) =>
      (
        await api<{ model: PlayerModel | null }>(
          `${SITE_API_ROOT}/users/${encodeURIComponent(userId)}/player-model`,
          { signal },
        )
      ).model,
    // Asked once a visit, like a player's Don: a play being watched does not change its player.
    staleTime: Infinity,
    retry: false,
  })

/** After a model was chosen, changed or removed. */
export const forgetPlayerModels = () => queryClient.invalidateQueries({ queryKey: key })

/** A model's file for the chart player to fetch, on the visitor's root and then the canonical one. */
export const modelFile = (
  { path, size, hash }: Omit<ModelFile, 'thumbnailPath'>,
  roots: readonly string[],
): RemoteFile => ({ urls: roots.map((root) => root + path), size, sha256: hash })
