import { afterEach, expect, it } from 'vitest'
import { queryClient } from '../query/client'
import { invalidateFollowingPlaylist, playlistKeys } from './playlists'

afterEach(() => queryClient.clear())

it('asks again on both sources for what depends on whom the viewer follows, and for nothing else', async () => {
  const stale = (['fanmade', 'official'] as const).flatMap((source) => [
    playlistKeys.system(source),
    playlistKeys.detail('following', source),
  ])
  const kept = [
    playlistKeys.detail('liked', 'fanmade'),
    playlistKeys.list({ q: '', sort: 'updated', page: 1 }, 'fanmade'),
  ]
  for (const key of [...stale, ...kept]) queryClient.setQueryData(key, {})
  await invalidateFollowingPlaylist()
  for (const key of stale) expect(queryClient.getQueryState(key)?.isInvalidated).toBe(true)
  for (const key of kept) expect(queryClient.getQueryState(key)?.isInvalidated).toBe(false)
})
