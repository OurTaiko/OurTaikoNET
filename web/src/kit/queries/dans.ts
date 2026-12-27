// The site's 段位 courses, the packs they are shown in, and the requests to change them. They
// belong to no song source, so nothing here follows the source being shown.
import { queryOptions } from '@tanstack/react-query'
import { api } from '../api/client'
import { endpoints } from '../api/endpoints'
import type { Dan, DanChange, DanChangeReview, DanPack } from '../api/types'
import { queryClient } from '../query/client'
import { danListKey, danListQuery } from '../search/catalogs'

export const danKeys = {
  all: () => ['dans'] as const,
  // The search of the whole site reads the list under the same key.
  list: danListKey,
  detail: (id: string) => [...danKeys.all(), 'detail', id] as const,
  packs: () => ['dan-packs'] as const,
  packList: () => [...danKeys.packs(), 'list'] as const,
  pack: (id: string) => [...danKeys.packs(), 'detail', id] as const,
  changes: () => ['dan-changes'] as const,
  changesOf: (id: string) => [...danKeys.changes(), 'of', id] as const,
  changeQueue: () => [...danKeys.changes(), 'queue'] as const,
}

export const danQueries = {
  list: danListQuery,
  detail: (id: string) =>
    queryOptions({
      queryKey: danKeys.detail(id),
      queryFn: ({ signal }) => api<Dan>(endpoints.dan(id), { signal }),
    }),
  /** The packs, the newest first; for those who manage them, the unpublished ones too. */
  packs: () =>
    queryOptions({
      queryKey: danKeys.packList(),
      queryFn: ({ signal }) =>
        api<{ packs: DanPack[] }>(endpoints.danPacks, { signal }).then(({ packs }) => packs),
    }),
  pack: (id: string) =>
    queryOptions({
      queryKey: danKeys.pack(id),
      queryFn: ({ signal }) => api<DanPack>(endpoints.danPack(id), { signal }),
    }),
  /** The requests to change a fixed course, the newest first. */
  changesOf: (id: string) =>
    queryOptions({
      queryKey: danKeys.changesOf(id),
      queryFn: ({ signal }) =>
        api<{ changes: DanChange[] }>(endpoints.danChanges(id), { signal }).then(
          ({ changes }) => changes,
        ),
    }),
  /** The requests that wait for a manager, the oldest first. */
  changeQueue: () =>
    queryOptions({
      queryKey: danKeys.changeQueue(),
      queryFn: ({ signal }) =>
        api<{ changes: DanChangeReview[] }>(endpoints.danChangeQueue, { signal }).then(
          ({ changes }) => changes,
        ),
    }),
}

/** After a course's score or comments changed: its card shows them, in the list and in its packs. */
export const invalidateDanCards = () =>
  Promise.all([
    queryClient.invalidateQueries({ queryKey: danKeys.list() }),
    queryClient.invalidateQueries({ queryKey: danKeys.packs() }),
  ])

/**
 * After a course or a pack was saved: a pack is told with its courses and a course with its
 * packs, so everything said of either before is out of date. So may a request be that waited to
 * change it: the server withdraws it when the course is saved unfixed, deleted or taken into a
 * formal pack.
 */
export const invalidateDans = () =>
  Promise.all([
    queryClient.invalidateQueries({ queryKey: danKeys.all() }),
    queryClient.invalidateQueries({ queryKey: danKeys.packs() }),
    queryClient.invalidateQueries({ queryKey: danKeys.changes() }),
  ])
