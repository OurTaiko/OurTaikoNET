// What the song source being shown says of its playlists. As with charts, the address is taken when
// a query is made: by the time the answer comes the visitor may be in another area.
import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { endpoints } from '../api/endpoints'
import type { MyPlaylists, Playlist, PlaylistPage } from '../api/types'
import { queryClient } from '../query/client'
import { SOURCE, sources, type SourceId } from '../source'

export type PlaylistQuery = { q: string; sort: string; page: number; owner?: string }

// `source` is named by the pages that belong to no source (the home page's recommended
// playlists): what they read of a source is kept under that source's keys, so what its own
// pages change reaches them too.
export const playlistKeys = {
  all: (source: SourceId = SOURCE) => [source, 'playlists'] as const,
  list: (query: PlaylistQuery, source?: SourceId) =>
    [...playlistKeys.all(source), 'list', query] as const,
  system: (source?: SourceId) => [...playlistKeys.all(source), 'system'] as const,
  /** The viewer's playlists, each saying whether it holds `chart` when one is named. */
  mine: (chart = '') => [...playlistKeys.all(), 'mine', chart] as const,
  /** The public ones of the playlists named, without their songs. */
  named: (ids: string[], source?: SourceId) => [...playlistKeys.all(source), 'named', ids] as const,
  detail: (id: string, source?: SourceId) => [...playlistKeys.all(source), 'detail', id] as const,
}

export const playlistQueries = {
  /** A page of the public list; the page before stays on show until the next one comes. */
  list: (query: PlaylistQuery) => {
    const address = endpoints.playlistList(query)
    return queryOptions({
      queryKey: playlistKeys.list(query),
      queryFn: ({ signal }) => api<PlaylistPage>(address, { signal }),
      placeholderData: keepPreviousData,
    })
  },
  system: () => {
    const address = endpoints.systemPlaylists
    return queryOptions({
      queryKey: playlistKeys.system(),
      queryFn: ({ signal }) =>
        api<{ items: Playlist[] }>(address, { signal }).then(({ items }) => items),
    })
  },
  mine: (chart?: string) => {
    const address = endpoints.myPlaylists(chart)
    return queryOptions({
      queryKey: playlistKeys.mine(chart),
      queryFn: ({ signal }) => api<MyPlaylists>(address, { signal }),
    })
  },
  detail: (id: string) => {
    const address = endpoints.playlist(id)
    return queryOptions({
      queryKey: playlistKeys.detail(id),
      queryFn: ({ signal }) => api<Playlist>(address, { signal }),
    })
  },
}

/** After a playlist's name, cover or favourites changed: every list may show it differently now. */
export const invalidatePlaylistLists = () =>
  queryClient.invalidateQueries({
    queryKey: playlistKeys.all(),
    predicate: ({ queryKey }) => queryKey[2] !== 'detail',
  })

/**
 * After the viewer followed or stopped following someone: the system playlist of the makers they
 * follow has other songs now, on each source, and may have come or gone.
 */
export const invalidateFollowingPlaylist = () =>
  Promise.all(
    sources.flatMap(({ id }) =>
      [playlistKeys.system(id), playlistKeys.detail('following', id)].map((queryKey) =>
        queryClient.invalidateQueries({ queryKey }),
      ),
    ),
  )

/** After a playlist's songs changed: its own page is out of date as well as the lists. */
export const invalidatePlaylists = () =>
  queryClient.invalidateQueries({ queryKey: playlistKeys.all() })
