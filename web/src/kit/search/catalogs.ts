// What the site keeps as whole lists and searches in the browser: the 段位 courses, each source's
// events, and the title catalog. Every page that reads one reads it through the query here, under
// the same key, so the 段位 dojo, the event pages, the title catalog and the search of the whole
// site share one answer; and every search of one goes by the matchers here.
import { queryOptions } from '@tanstack/react-query'
import { ApiError, api } from '../api/client'
import { SITE_API_ROOT, sourceApi } from '../api/config'
import type { ChartBase, Dan, DanList, SiteEvent } from '../api/types'
import { danNames } from '../dan-names'
import type { SourceId } from '../source'
import { textMatches } from './text'

/** The published 段位 courses, as the dojo lists them, and whether one may mix the sources. */
export const danListKey = () => ['dans', 'list'] as const
export const danListQuery = () =>
  queryOptions({
    queryKey: danListKey(),
    queryFn: ({ signal }) => api<DanList>(`${SITE_API_ROOT}/dans`, { signal }),
  })

/** A source's events, the newest first, past ones too. */
export const eventListKey = (source: SourceId) => [source, 'events'] as const
export const eventListAddress = (source: SourceId) => `${sourceApi(source)}/events`
export const eventListQuery = (source: SourceId) =>
  queryOptions({
    queryKey: eventListKey(source),
    queryFn: ({ signal }) =>
      api<{ items: SiteEvent[] }>(eventListAddress(source), { signal }).then((page) => page.items),
  })

/** What a search needs of a title in the catalog; the players' pages read the rest of it. */
export type CatalogTitle = {
  id: string
  name: string
  nameTranslations: Record<string, string>
  description: string
  obtain: string
  ownerName: string
}

/**
 * The public titles, with the rules that give them: the whole answer, as the title catalog
 * reads it (T says how much of it the reader looks at).
 */
export const titleCatalogKey = () => ['players', 'titles'] as const
export const titleCatalogQuery = <T extends { titles: CatalogTitle[] }>() =>
  queryOptions({
    queryKey: titleCatalogKey(),
    queryFn: ({ signal }) => api<T>(`${SITE_API_ROOT}/titles`, { signal }),
  })

/**
 * A chart of a source by its number or ID, as its own address takes them, for a search that may
 * be one. A source without it answers 404, which is no failure here: null.
 */
export const chartLookupQuery = (source: SourceId, key: string) => {
  const address = `${sourceApi(source)}/charts/${encodeURIComponent(key)}`
  return queryOptions({
    queryKey: [source, 'charts', 'lookup', key] as const,
    queryFn: ({ signal }) =>
      api<ChartBase>(address, { signal }).catch((error: unknown) => {
        if (error instanceof ApiError && error.status === 404) return null
        throw error
      }),
    retry: false,
  })
}

/**
 * Whether a 段位 course answers a search: by its name in any language, its maker, code, the 段位
 * it stands for, the packs it is in, or its songs' names. A hidden song is not found by a name the visitor is not
 * shown: only its maker (readsHidden) finds the course by it.
 */
export function danMatches(dan: Dan, query: string, readsHidden: boolean) {
  return textMatches(
    [
      ...Object.values(dan.title),
      dan.owner,
      dan.code,
      dan.rewards.dan === undefined ? '' : danNames[dan.rewards.dan],
      ...dan.packs.flatMap((pack) => Object.values(pack.title)),
      ...dan.songs
        .filter((song) => !song.hidden || readsHidden)
        .flatMap((song) => [
          song.title,
          song.subtitle,
          ...Object.values(song.titleTranslations ?? {}),
        ]),
    ],
    query,
  )
}

/** Whether a title answers a search: its name in any language, what it says, how it is obtained, its maker. */
export const titleMatches = (title: CatalogTitle, query: string) =>
  textMatches(
    [
      title.name,
      ...Object.values(title.nameTranslations),
      title.description,
      title.obtain,
      title.ownerName,
    ],
    query,
  )

/** Whether an event answers a search: its name, ID or description. */
export const eventMatches = (event: SiteEvent, query: string) =>
  textMatches([event.name, event.id, event.description], query)

/** Where a 段位 course's page is. */
export const danAddress = (id: string) => `/dans/${encodeURIComponent(id)}`
/** Where a pack of them is. */
export const danPackAddress = (id: string) => `/dans/packs/${encodeURIComponent(id)}`

/** Where a title is shown: the catalog, searched for its name. */
export const titleAddress = (title: Pick<CatalogTitle, 'name'>) =>
  `/titles?${new URLSearchParams({ q: title.name })}`
