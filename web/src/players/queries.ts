// What the server says of players: their profiles, scores, titles and Don, the title catalog, and
// the panels of the site's administrator. These pages belong to no source, so what comes from a
// song source names that source itself, in its key and in its address.
import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import { api as sourceRead } from '@sitekit/api/client'
import type { ChartBase, ChartList, Playlist, PlaylistPage } from '@sitekit/api/types'
import { supportsChart } from '@sitekit/courses'
import { playlistKeys } from '@sitekit/queries/playlists'
import { queryClient } from '@sitekit/query/client'
import { titleCatalogKey, titleCatalogQuery } from '@sitekit/search/catalogs'
import type { PlayerModel } from '@sitekit/player-model'
import type { SourceId } from '@sitekit/source'
import { api } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type {
  Activity,
  Announcement,
  Dans,
  FeaturedPlaylists,
  Group,
  GroupMember,
  HeldTitle,
  ListedTitle,
  ModelVersion,
  MyModels,
  MyTitles,
  PlayerReport,
  PlayerStats,
  PublicProfile,
  QueuedModelReview,
  ScorePage,
  ScoreSort,
  ScoreView,
  ReviewPage,
  RewardRule,
  RuleCategories,
  TitleParts,
  VisitReport,
} from '@players/api/types'
import type { GameSettings } from '@players/game-settings'
import { sourceApi } from '@players/components/song-tile'
import { forgetDonCatalog, readDonCatalog } from '@players/don-catalog'
import { withTotals, type ProfileAnswer } from '@players/profile-totals'
import type { DonLook } from '@sitekit/don3d'

/** One page of a list of a player's things. */
export type Page<T> = { items: T[]; total: number; page: number; pageSize: number }

/** Which plays: all, those played alone, or those played by two together. */
export type Together = 'all' | 'solo' | 'two'

export type ScoreFilter = {
  view: ScoreView
  sort: ScoreSort
  source: string
  course?: string
  /** All of them when left out. */
  together?: Together
  page: number
}

export type DonAnswer = { look: DonLook }

export const playerKeys = {
  all: () => ['players'] as const,
  user: (id: string) => [...playerKeys.all(), 'user', id] as const,
  profile: (id: string) => [...playerKeys.user(id), 'profile'] as const,
  scores: (id: string, filter: ScoreFilter) =>
    // What was not chosen is the same list as the choice of everything.
    [
      ...playerKeys.user(id),
      'scores',
      { ...filter, course: filter.course || '', together: filter.together ?? 'all' },
    ] as const,
  stats: (id: string) => [...playerKeys.user(id), 'stats'] as const,
  report: (id: string, period: string) => [...playerKeys.user(id), 'report', period] as const,
  heldTitles: (id: string) => [...playerKeys.user(id), 'titles'] as const,
  dans: (id: string) => [...playerKeys.user(id), 'dans'] as const,
  don: (id: string, mine: boolean) => [...playerKeys.user(id), 'don', mine] as const,
  donItems: (mine: boolean) => [...playerKeys.all(), 'don-items', mine] as const,
  // The search of the whole site reads the catalog under the same key.
  titles: titleCatalogKey,
  titleParts: () => [...playerKeys.all(), 'title-parts'] as const,
  myTitles: () => [...playerKeys.all(), 'my-titles'] as const,
  myGameSettings: () => [...playerKeys.all(), 'my-game-settings'] as const,
  adminTitles: () => [...playerKeys.all(), 'admin-titles'] as const,
  reviews: (status: 'pending' | 'decided', page: number) =>
    [...playerKeys.all(), 'title-reviews', status, page] as const,
  models: (page: number, q: string) => [...playerKeys.all(), 'models', page, q] as const,
  modelVersions: (id: string, page: number) =>
    [...playerKeys.all(), 'model-versions', id, page] as const,
  myModels: () => [...playerKeys.all(), 'my-models'] as const,
  adminModels: (page: number, q: string) => [...playerKeys.all(), 'admin-models', page, q] as const,
  modelReviews: (status: 'pending' | 'decided', page: number) =>
    [...playerKeys.all(), 'model-reviews', status, page] as const,
  activity: () => [...playerKeys.all(), 'activity'] as const,
  featured: () => [...playerKeys.all(), 'featured'] as const,
  announcements: () => [...playerKeys.all(), 'announcements'] as const,
  announcementPage: (page: number, pageSize: number) =>
    [...playerKeys.announcements(), page, pageSize] as const,
  announcement: (id: string) => [...playerKeys.announcements(), 'one', id] as const,
  manage: () => [...playerKeys.all(), 'manage'] as const,
  groups: () => [...playerKeys.manage(), 'groups'] as const,
  members: () => [...playerKeys.manage(), 'members'] as const,
  found: (text: string) => [...playerKeys.manage(), 'found', text] as const,
  visits: (period: number, zone: string) => [...playerKeys.all(), 'visits', period, zone] as const,
  // What a song source says, which the pages of that source can change.
  ofSource: (source: SourceId) => [source, 'players'] as const,
  ownerCharts: (source: SourceId, id: string) =>
    [...playerKeys.ofSource(source), 'charts', id] as const,
  works: (host: SourceId | '', address: string, page: number) =>
    [host, 'players', 'works', address, page] as const,
  library: (source: SourceId) => [...playerKeys.ofSource(source), 'library'] as const,
}

// Charts, playlists and comments are changed on the pages of a source, which do not know what is
// kept here: what those lists say is shown at once and asked again each time they are opened.
const askedOnEachOpening = 0

export const playerQueries = {
  profile: (id: string) =>
    queryOptions({
      queryKey: playerKeys.profile(id),
      queryFn: async ({ signal }): Promise<PublicProfile> =>
        withTotals(await api<ProfileAnswer>(endpoints.user(id), { signal })),
      // Its numbers count what is done on the pages of the sources.
      staleTime: askedOnEachOpening,
    }),
  /** A player's month ("2026-11") or year ("2026") on every source. */
  report: (id: string, period: string) =>
    queryOptions({
      queryKey: playerKeys.report(id, period),
      queryFn: ({ signal }) => api<PlayerReport>(endpoints.userReport(id, period), { signal }),
    }),
  /** A player's plays summed up: crowns, star levels and the last 30 days. */
  stats: (id: string) =>
    queryOptions({
      queryKey: playerKeys.stats(id),
      queryFn: ({ signal }) => api<PlayerStats>(endpoints.userStats(id), { signal }),
    }),
  /** A page of a player's scores; the page before stays on show until the next one comes. */
  scores: (id: string, filter: ScoreFilter) => {
    const { view, sort, source, course, together = 'all', page } = filter
    const query = new URLSearchParams({ view, sort, source, page: String(page) })
    if (course) query.set('course', course)
    if (together !== 'all') query.set('twoPlayer', String(together === 'two'))
    const address = endpoints.userScores(id, query)
    return queryOptions({
      queryKey: playerKeys.scores(id, filter),
      queryFn: ({ signal }) => api<ScorePage>(address, { signal }),
      placeholderData: keepPreviousData,
    })
  },
  /** The parts and presets: they change only when a part is added, so one read lasts the visit. */
  titleParts: () =>
    queryOptions({
      queryKey: playerKeys.titleParts(),
      queryFn: ({ signal }) => api<TitleParts>(endpoints.titleParts, { signal }),
      staleTime: Infinity,
    }),
  heldTitles: (id: string) =>
    queryOptions({
      queryKey: playerKeys.heldTitles(id),
      queryFn: ({ signal }) => api<{ titles: HeldTitle[] }>(endpoints.userTitles(id), { signal }),
    }),
  dans: (id: string) =>
    queryOptions({
      queryKey: playerKeys.dans(id),
      queryFn: ({ signal }) => api<Dans>(endpoints.userDans(id), { signal }),
    }),
  /**
   * A player's Don, which seeds the dressing room: read afresh each time the tab is opened, and
   * not again while it is open, where the player may be halfway through changing it.
   */
  don: (id: string, mine: boolean) => {
    const address = mine ? endpoints.myDon : endpoints.userDon(id)
    return queryOptions({
      queryKey: playerKeys.don(id, mine),
      queryFn: ({ signal }) => api<DonAnswer>(address, { signal }),
      staleTime: Infinity,
      gcTime: 0,
    })
  },
  titles: () =>
    titleCatalogQuery<{
      titles: ListedTitle[]
      rules?: RewardRule[]
      categories?: RuleCategories
    }>(),
  /** The titles the signed-in player made, with each one's latest review. */
  myTitles: () =>
    queryOptions({
      queryKey: playerKeys.myTitles(),
      queryFn: ({ signal }) => api<MyTitles>(endpoints.myTitles, { signal }),
    }),
  /** The signed-in player's own game settings; one they have not set is absent. */
  myGameSettings: () =>
    queryOptions({
      queryKey: playerKeys.myGameSettings(),
      queryFn: ({ signal }) =>
        api<{ settings: GameSettings }>(endpoints.myGameSettings, { signal }).then(
          (answer) => answer.settings,
        ),
    }),
  /** Every title there is, private ones too, for the title managers. */
  adminTitles: () =>
    queryOptions({
      queryKey: playerKeys.adminTitles(),
      queryFn: ({ signal }) => api<{ titles: ListedTitle[] }>(endpoints.adminTitles, { signal }),
    }),
  /** The requests for review that wait for a title manager, or the ones decided. */
  reviews: (status: 'pending' | 'decided', page: number) =>
    queryOptions({
      queryKey: playerKeys.reviews(status, page),
      queryFn: ({ signal }) =>
        api<ReviewPage>(endpoints.adminTitleReviews(status, page), { signal }),
      placeholderData: keepPreviousData,
    }),
  /** The models anyone may use, the most used first. */
  models: (page: number, q: string) =>
    queryOptions({
      queryKey: playerKeys.models(page, q),
      queryFn: ({ signal }) => api<Page<PlayerModel>>(endpoints.playerModels(page, q), { signal }),
      placeholderData: keepPreviousData,
    }),
  /** Every version of a model that the visitor may see, the newest first. */
  modelVersions: (id: string, page: number) =>
    queryOptions({
      queryKey: playerKeys.modelVersions(id, page),
      queryFn: ({ signal }) =>
        api<Page<ModelVersion>>(endpoints.playerModelVersions(id, page), { signal }),
      placeholderData: keepPreviousData,
    }),
  /** The models the signed-in player uploaded, and the one they use. */
  myModels: () =>
    queryOptions({
      queryKey: playerKeys.myModels(),
      queryFn: ({ signal }) => api<MyModels>(endpoints.myPlayerModels, { signal }),
    }),
  /** Every model there is, private ones too, for the title managers. */
  adminModels: (page: number, q: string) =>
    queryOptions({
      queryKey: playerKeys.adminModels(page, q),
      queryFn: ({ signal }) =>
        api<Page<PlayerModel>>(endpoints.adminPlayerModels(page, q), { signal }),
      placeholderData: keepPreviousData,
    }),
  modelReviews: (status: 'pending' | 'decided', page: number) =>
    queryOptions({
      queryKey: playerKeys.modelReviews(status, page),
      queryFn: ({ signal }) =>
        api<Page<QueuedModelReview>>(endpoints.adminPlayerModelReviews(status, page), { signal }),
      placeholderData: keepPreviousData,
    }),
  activity: () =>
    queryOptions({
      queryKey: playerKeys.activity(),
      queryFn: ({ signal }) => api<{ items: Activity[] }>(endpoints.activity, { signal }),
    }),
  /** The playlists the home page recommends: which they are, not what is in them. */
  featured: () =>
    queryOptions({
      queryKey: playerKeys.featured(),
      queryFn: ({ signal }) => api<FeaturedPlaylists>(endpoints.featuredPlaylists, { signal }),
    }),
  /** The site's announcements, pinned ones first and then the newest, a page at a time. */
  announcements: (page: number, pageSize: number) =>
    queryOptions({
      queryKey: playerKeys.announcementPage(page, pageSize),
      queryFn: ({ signal }) =>
        api<Page<Announcement>>(endpoints.announcements(page, pageSize), { signal }),
    }),
  /** One announcement, whole. */
  announcement: (id: string) =>
    queryOptions({
      queryKey: playerKeys.announcement(id),
      queryFn: ({ signal }) => api<Announcement>(endpoints.announcement(id), { signal }),
    }),
  /** The public ones of a source's playlists named, in the order named, without their songs. */
  playlistsNamed: (source: SourceId, ids: string[]) =>
    queryOptions({
      queryKey: playlistKeys.named(ids, source),
      queryFn: async ({ signal }) => {
        const address = `${sourceApi(source)}/playlists?ids=${ids.join(',')}`
        return (await sourceRead<PlaylistPage>(address, { signal })).items
      },
      staleTime: askedOnEachOpening,
    }),
  /** A source's public playlists whose name or description has `text`, the most kept first. */
  playlistsFound: (source: SourceId, text: string) => {
    const query = { q: text, sort: 'favorites', page: 1 }
    return queryOptions({
      queryKey: playlistKeys.list(query, source),
      queryFn: async ({ signal }) => {
        const address = `${sourceApi(source)}/playlists?${new URLSearchParams({ q: text, sort: query.sort })}`
        return (await sourceRead<PlaylistPage>(address, { signal })).items
      },
    })
  },
  /** A playlist of a source with its songs, as its own page there reads it. */
  playlist: (source: SourceId, id: string) =>
    queryOptions({
      queryKey: playlistKeys.detail(id, source),
      queryFn: ({ signal }) =>
        sourceRead<Playlist>(`${sourceApi(source)}/playlists/${encodeURIComponent(id)}`, {
          signal,
        }),
    }),
  groups: () =>
    queryOptions({
      queryKey: playerKeys.groups(),
      queryFn: ({ signal }) => api<{ groups: Group[] }>(endpoints.groups, { signal }),
    }),
  members: () =>
    queryOptions({
      queryKey: playerKeys.members(),
      queryFn: ({ signal }) => api<{ users: GroupMember[] }>(endpoints.groupMembers, { signal }),
    }),
  found: (text: string) =>
    queryOptions({
      queryKey: playerKeys.found(text),
      queryFn: ({ signal }) =>
        api<{ users: GroupMember[] }>(endpoints.findPlayers(text), { signal }),
    }),
  /** A period's report, with the period it is of: the one before stays up while the next is read. */
  visits: (period: number, zone: string) =>
    queryOptions({
      queryKey: playerKeys.visits(period, zone),
      queryFn: async ({ signal }) => ({
        period,
        report: await api<VisitReport>(endpoints.visitReport(period, zone), { signal }),
      }),
      placeholderData: keepPreviousData,
    }),
  /** The charts a player uploaded to a source that this site can show. */
  ownerCharts: (source: SourceId, id: string) =>
    queryOptions({
      queryKey: playerKeys.ownerCharts(source, id),
      queryFn: async ({ signal }) => {
        const address = `${sourceApi(source)}/charts?owner=${encodeURIComponent(id)}`
        const list = await sourceRead<ChartList>(address, { signal })
        return list.items.filter(supportsChart).map((chart: ChartBase) => ({ source, chart }))
      },
      staleTime: askedOnEachOpening,
    }),
  /**
   * One page of a list of a player's things in a source, or of the site's own (''); `address` is
   * the list's, without it.
   */
  works: <T>(host: SourceId | '', address: string, page: number) =>
    queryOptions({
      queryKey: playerKeys.works(host, address, page),
      queryFn: ({ signal }) =>
        sourceRead<Page<T>>(`${address}${address.includes('?') ? '&' : '?'}page=${page}`, {
          signal,
        }),
      staleTime: askedOnEachOpening,
    }),
  /** A source's newest songs and how many it has. */
  library: (source: SourceId) =>
    queryOptions({
      queryKey: playerKeys.library(source),
      queryFn: async ({ signal }) => {
        const list = await sourceRead<ChartList>(`${sourceApi(source)}/charts`, { signal })
        return { total: list.total, items: list.items.filter(supportsChart) }
      },
      staleTime: askedOnEachOpening,
    }),
}

// The catalog is the same for every page and every player, and readDonCatalog reads it once.
export const donCatalogQuery = queryOptions({
  queryKey: ['don', 'catalog'] as const,
  queryFn: () => readDonCatalog(),
  staleTime: Infinity,
})

/** After an administrator added a part of the Don: the catalog is read again, with it. */
export const refreshDonCatalog = () => {
  forgetDonCatalog()
  return queryClient.invalidateQueries({ queryKey: donCatalogQuery.queryKey })
}

/**
 * After a title or a part of the Don was changed, given or taken back: the catalog, the nameplates
 * that show it and what each player holds may all read differently now.
 */
export const invalidatePlayers = () => queryClient.invalidateQueries({ queryKey: playerKeys.all() })

/** After a player's groups were set; rejects when the panel's lists could not be read again. */
export const invalidateManage = async () => {
  // A search may be given up while it is read again, which says nothing of what was saved.
  void queryClient.invalidateQueries({ queryKey: [...playerKeys.manage(), 'found'] })
  await Promise.all(
    [playerKeys.groups(), playerKeys.members()].map((queryKey) =>
      queryClient.invalidateQueries({ queryKey }, { throwOnError: true }),
    ),
  )
}
