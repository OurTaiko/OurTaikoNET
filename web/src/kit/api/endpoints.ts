// API addresses both sites have. A site's api/endpoints.ts spreads these and
// adds its own.
import { API_ROOT, SITE_API_ROOT, sourceApi } from './config'
import { BASE, onAreaChange, SOURCE } from '../source'
import type { ChartBase } from './types'

export function withQuery(url: string, values: Record<string, string | number>): string {
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(values)) query.set(key, String(value))
  return query.size ? `${url}?${query}` : url
}
export const chartPath = (id: string) => `${API_ROOT}/charts/${encodeURIComponent(id)}`
const danPath = (id: string) => `${SITE_API_ROOT}/dans/${encodeURIComponent(id)}`
const siteCommentPath = (id: string) => `${SITE_API_ROOT}/comments/${encodeURIComponent(id)}`
const playlistPath = (id: string) => `${API_ROOT}/playlists/${encodeURIComponent(id)}`

/** The chart list's search, page and filters; an empty or absent filter is left out. */
export type ChartQuery = {
  q: string
  page: number
  /** Charts in a page, 1 to 100; left out, 24. */
  pageSize?: number
  order?: string
  /** Charts a user owns (their user page). */
  owner?: string
  [filter: string]: string | number | undefined
}

const build = () =>
  ({
    me: `${API_ROOT}/me`,
    // 段位 courses and their packs are the site's, outside any source.
    dans: `${SITE_API_ROOT}/dans`,
    dan: danPath,
    danVote: (id: string) => `${danPath(id)}/vote`,
    danFix: (id: string) => `${danPath(id)}/fix`,
    /** For the site's administrator: POST {until} marks the course's chart changes seen. */
    danChartChangesSeen: (id: string) => `${danPath(id)}/chart-changes/seen`,
    danComments: (id: string) => `${danPath(id)}/comments`,
    danChanges: (id: string) => `${danPath(id)}/changes`,
    danChange: (id: string, change: string) =>
      `${danPath(id)}/changes/${encodeURIComponent(change)}`,
    /** For a manager: GET the requests waiting, over all courses. */
    danChangeQueue: `${SITE_API_ROOT}/dan-changes`,
    /** For a manager: POST {approve, reply}. */
    danChangeDecision: (change: string) =>
      `${SITE_API_ROOT}/dan-changes/${encodeURIComponent(change)}/decision`,
    danPacks: `${SITE_API_ROOT}/dan-packs`,
    danPack: (id: string) => `${SITE_API_ROOT}/dan-packs/${encodeURIComponent(id)}`,
    /** One of the site's own comments (under a 段位 course), its vote and its thread. */
    siteComment: siteCommentPath,
    siteCommentVote: (id: string) => `${siteCommentPath(id)}/vote`,
    siteCommentThread: (id: string, sort: string) => withQuery(siteCommentPath(id), { sort }),
    categories: `${API_ROOT}/categories`,
    /** GET: the source's events, with what each asks and whether the viewer meets it. */
    events: `${API_ROOT}/events`,
    /** GET: the tag catalog. For a manager, POST {names} adds an official tag. */
    tags: `${API_ROOT}/tags`,
    /** For a manager: PATCH {names?, official?}, DELETE. */
    tag: (tag: string) => `${API_ROOT}/tags/${encodeURIComponent(tag)}`,
    /** For a manager: POST {into} gives the tag's votes to another and deletes it. */
    tagMerge: (tag: string) => `${API_ROOT}/tags/${encodeURIComponent(tag)}/merge`,
    /** For a manager: GET ?status=&page= the reports by chart and tag. */
    tagReports: `${API_ROOT}/tag-reports`,
    /** For a manager: POST {chartId, tag, uphold}. */
    tagReportDecision: `${API_ROOT}/tag-reports/decision`,
    uploadRules: `${API_ROOT}/upload-rules`,
    // The site has one sign-in, outside any source. It returns to a page of this source.
    logout: `${SITE_API_ROOT}/auth/logout`,
    login: (returnTo: string) =>
      withQuery(`${SITE_API_ROOT}/auth/sso/login`, { returnTo: BASE + returnTo }),
    accountRegister: `${SITE_API_ROOT}/auth/account/register`,
    accountProfile: `${SITE_API_ROOT}/auth/account/profile`,
    /** The account center's page where social accounts (bilibili) are bound. */
    accountConnections: `${SITE_API_ROOT}/auth/account/connections`,
    charts: `${API_ROOT}/charts`,
    /** One file of a chart to be submitted, staged ahead of it (uploadChart). */
    uploads: `${API_ROOT}/uploads`,
    chartList: (query: ChartQuery, mine = false, source = SOURCE) =>
      withQuery(
        `${sourceApi(source)}${mine ? '/me/charts' : '/charts'}`,
        Object.fromEntries(
          Object.entries(query).filter(
            (entry): entry is [string, string | number] =>
              entry[1] !== '' && entry[1] !== undefined,
          ),
        ),
      ),
    /** Writes (PATCH, DELETE); reading a chart goes through chartDetail. */
    chart: chartPath,
    /**
     * GET /charts/{id} reads {id} as `by` says: the chart's ID, its number, or (Database) its
     * Nijiiro ID. An empty `by` leaves it to the server: 32 hex digits are an ID, the rest a number.
     */
    chartDetail: (id: string, by = 'id') => withQuery(chartPath(id), by ? { by } : {}),
    collaborations: (id: string) => `${chartPath(id)}/collaborations`,
    collaboration: (id: string, invitation: string) =>
      `${chartPath(id)}/collaborations/${encodeURIComponent(invitation)}`,
    /** A manager's deletion of a chart that breaks the rules, which tells its owners why. */
    chartRemoval: (id: string) => `${chartPath(id)}/removal`,
    chartOwnership: (id: string) => `${chartPath(id)}/owners/me`,
    /** PUT {userIds}: a manager names the chart's owners (chart-owners-dialog.tsx). */
    chartOwners: (id: string) => `${chartPath(id)}/owners`,
    /** GET: the chart's tags and the viewer's part in them; POST {name}: add the tag so named. */
    chartTags: (id: string) => `${chartPath(id)}/tags`,
    /** PUT {vote: 1 | 0}: the viewer's own vote for the tag on the chart. */
    chartTag: (id: string, tag: string) => `${chartPath(id)}/tags/${encodeURIComponent(tag)}`,
    /** POST {reason}: the viewer says the tag does not belong on the chart. */
    chartTagReports: (id: string, tag: string) =>
      `${chartPath(id)}/tags/${encodeURIComponent(tag)}/reports`,
    chartFiles: (id: string) => `${chartPath(id)}/files`,
    /** PUT: the background movie on its own, with an optional movieOffset. */
    chartMovie: (id: string) => `${chartPath(id)}/movie`,
    chartFilesPreview: (id: string) => `${chartPath(id)}/files/preview`,
    /** The stored files' manifest: each file's path under the distribution root, size and SHA-256. */
    resources: (id: string) => `${chartPath(id)}/resources`,
    cover: (id: string) => `${chartPath(id)}/cover`,
    leaderboard: (id: string, query: { difficultyId?: number; page: number }) =>
      withQuery(`${chartPath(id)}/leaderboard`, query),
    score: (id: string) => `${API_ROOT}/scores/${encodeURIComponent(id)}`,
    /** A play's recording as it was made, with the files it was made on. */
    scoreReplay: (id: string) => `${API_ROOT}/scores/${encodeURIComponent(id)}/replay`,
    /** A player's plays on this source; `difficultyId` narrows them to one block. */
    userScores: (id: string, query: { view: 'best' | 'all'; difficultyId: number }) =>
      withQuery(`${API_ROOT}/users/${encodeURIComponent(id)}/scores`, query),
    /** GET: the chart's updates, the newest first. */
    chartVersions: (id: string) => `${chartPath(id)}/versions`,
    /** Publishes, hides or brings back a chart (chart-status.tsx). */
    chartStatus: (id: string) => `${chartPath(id)}/status`,
    chartVote: (id: string) => `${chartPath(id)}/vote`,
    newComment: (chartId: string) => `${chartPath(chartId)}/comments`,
    comment: (id: string) => `${API_ROOT}/comments/${encodeURIComponent(id)}`,
    commentThread: (id: string, sort: string) =>
      withQuery(`${API_ROOT}/comments/${encodeURIComponent(id)}`, { sort }),
    commentVote: (id: string) => `${API_ROOT}/comments/${encodeURIComponent(id)}/vote`,
    userComments: (id: string, query: { sort: string; page: number }) =>
      withQuery(`${API_ROOT}/users/${encodeURIComponent(id)}/comments`, query),
    playlists: `${API_ROOT}/playlists`,
    playlistList: (query: { q: string; sort: string; page: number; owner?: string }) =>
      withQuery(`${API_ROOT}/playlists`, query),
    systemPlaylists: `${API_ROOT}/playlists/system`,
    myPlaylists: (chart?: string) => withQuery(`${API_ROOT}/me/playlists`, chart ? { chart } : {}),
    playlist: playlistPath,
    playlistCover: (id: string) => `${playlistPath(id)}/cover`,
    playlistItem: (id: string, chart: string) =>
      `${playlistPath(id)}/items/${encodeURIComponent(chart)}`,
    playlistOrder: (id: string) => `${playlistPath(id)}/order`,
    playlistFavorite: (id: string) => `${playlistPath(id)}/favorite`,
    resource: (chart: Pick<ChartBase, 'id'>, kind: 'audio' | 'tja' | 'movie' | 'bgimage') =>
      `${chartPath(chart.id)}/${kind}`,
  }) as const
// The addresses are those of the source being shown, so they are made again when it changes.
export let endpoints = build()
onAreaChange(() => {
  endpoints = build()
})
