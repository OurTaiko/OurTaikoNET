// The search of the whole site, as both its page (/search) and the suggestions under the top
// bar's box ask it: each source's songs by the server's search, the 段位 courses, events and
// titles by the matchers of ./catalogs, and what the text may be the very name of.
import { useQueries, useQuery } from '@tanstack/react-query'
import type { ChartBase, ChartList, Dan, SiteEvent } from '../api/types'
import { chartQueries } from '../queries/charts'
import { useSession } from '../session'
import type { SourceId } from '../source'
import {
  chartLookupQuery,
  danListQuery,
  danMatches,
  eventListQuery,
  eventMatches,
  titleCatalogQuery,
  titleMatches,
  type CatalogTitle,
} from './catalogs'
import { directQuery } from './text'

// The official songs first: a name typed here is most often one of theirs.
export const searchSources: SourceId[] = ['official', 'fanmade']

/** What a search is the very name of: a chart by its number or ID, or a 段位 course by its code. */
export type DirectHit =
  | { kind: 'chart'; source: SourceId; chart: ChartBase }
  | { kind: 'dan'; source: SourceId; dan: Dan }

export type SiteSearchResult = {
  /** Each source's first page of songs, in the order of searchSources; undefined until read. */
  charts: (ChartList | undefined)[]
  dans: { source: SourceId; dan: Dan }[]
  events: { source: SourceId; event: SiteEvent }[]
  titles: CatalogTitle[]
  direct: DirectHit[]
  /** Whether every part has answered, or failed. */
  settled: boolean
  /** Whether a part could not be read; what the others found is still given. */
  failed: boolean
}

/**
 * Searches the whole site for `query` once `enabled`: `songs` charts of each source by
 * relevance, and every course, event and title that answers it.
 */
export function useSiteSearch(
  query: string,
  { enabled, songs }: { enabled: boolean; songs: number },
): SiteSearchResult {
  const q = query.trim()
  const on = enabled && !!q
  const user = useSession().user
  const charts = useQueries({
    queries: searchSources.map((source) => ({
      ...chartQueries.list({ q, page: 1, pageSize: songs, order: 'relevance' }, false, source),
      enabled: on,
      // Never another search's songs under this one's name.
      placeholderData: undefined,
    })),
  })
  // The lists read whole are kept a while: they are what every search goes through.
  const dans = useQueries({
    queries: searchSources.map((source) => ({
      ...danListQuery(source),
      enabled: on,
      retry: false,
    })),
  })
  const events = useQueries({
    queries: searchSources.map((source) => ({
      ...eventListQuery(source),
      enabled: on,
      retry: false,
    })),
  })
  const titles = useQuery({ ...titleCatalogQuery(), enabled: on, retry: false })
  const direct = directQuery(q)
  const lookups = useQueries({
    queries: searchSources.map((source) => ({
      ...chartLookupQuery(source, direct.chart ?? ''),
      enabled: on && !!direct.chart,
    })),
  })

  const foundDans = searchSources.flatMap((source, i) =>
    (dans[i].data ?? [])
      .filter((dan) => danMatches(dan, q, user?.id === dan.ownerId))
      .map((dan) => ({ source, dan })),
  )
  const hits: DirectHit[] = [
    ...searchSources.flatMap((source, i) => {
      const chart = direct.chart ? lookups[i].data : null
      return chart ? [{ kind: 'chart' as const, source, chart }] : []
    }),
    ...foundDans
      .filter(({ dan }) => direct.danCode && dan.code === direct.danCode)
      .map(({ source, dan }) => ({ kind: 'dan' as const, source, dan })),
  ]
  const parts = [charts, dans, events, [titles], direct.chart ? lookups : []].flat()
  return {
    charts: charts.map((list) => (on ? list.data : undefined)),
    dans: on ? foundDans : [],
    events: on
      ? searchSources.flatMap((source, i) =>
          (events[i].data ?? [])
            .filter((event) => eventMatches(event, q))
            .map((event) => ({ source, event })),
        )
      : [],
    titles: on ? (titles.data?.titles ?? []).filter((title) => titleMatches(title, q)) : [],
    direct: on ? hits : [],
    settled: on && parts.every((part) => !part.isPending),
    failed: parts.some((part) => part.isError),
  }
}
