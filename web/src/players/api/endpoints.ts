// Browser requests stay on the website origin, which also serves the API.
const API_ROOT = '/api/v2'
export const endpoints = {
  me: `${API_ROOT}/me`,
  logout: `${API_ROOT}/auth/logout`,
  login: (returnTo: string) =>
    `${API_ROOT}/auth/sso/login?returnTo=${encodeURIComponent(returnTo)}`,
  account: (page: 'profile' | 'register') => `${API_ROOT}/auth/account/${page}`,
  nameplate: `${API_ROOT}/me/nameplate`,
  // The 3D Don: the costume catalog, one's own look (GET/PUT), anyone's.
  donCatalog: `${API_ROOT}/don/catalog`,
  // Which parts of the Don are locked and the rules that give them; what the player owns.
  donItems: `${API_ROOT}/don/items`,
  myDonItems: `${API_ROOT}/me/don/items`,
  adminDonLock: (part: string, id: number) => `${API_ROOT}/admin/don/locks/${part}/${id}`,
  adminDonGrants: `${API_ROOT}/admin/don/grants`,
  adminDonItems: `${API_ROOT}/admin/don/items`,
  adminDonRules: (part: string, id: number) => `${API_ROOT}/admin/don/items/${part}/${id}/rules`,
  myDon: `${API_ROOT}/me/don`,
  // The player's own game settings, which the game reads: all of them (GET), some of them (PATCH).
  myGameSettings: `${API_ROOT}/me/game-settings`,
  userDon: (id: string) => `${API_ROOT}/users/${id}/don`,
  // The parts titles are made of and the looks to start from.
  titleParts: `${API_ROOT}/title/items`,
  // What players have just done on either source, for the home page.
  activity: `${API_ROOT}/activity`,
  // The playlists the home page recommends, and where its administrator sets them (PUT).
  featuredPlaylists: `${API_ROOT}/featured-playlists`,
  adminFeaturedPlaylists: `${API_ROOT}/admin/featured-playlists`,
  // The site's announcements, a page at a time, and where its administrator writes them (POST
  // a new one; PUT or DELETE one by its id).
  announcements: (page: number, pageSize: number) =>
    `${API_ROOT}/announcements?page=${page}&pageSize=${pageSize}`,
  announcement: (id: string) => `${API_ROOT}/announcements/${encodeURIComponent(id)}`,
  // The comments under one, and one of the site's comments by its id: itself (GET with an
  // order for its thread, PATCH, DELETE) and the viewer's vote on it.
  announcementComments: (id: string) =>
    `${API_ROOT}/announcements/${encodeURIComponent(id)}/comments`,
  comment: (id: string) => `${API_ROOT}/comments/${encodeURIComponent(id)}`,
  commentVote: (id: string) => `${API_ROOT}/comments/${encodeURIComponent(id)}/vote`,
  adminAnnouncements: `${API_ROOT}/admin/announcements`,
  adminAnnouncement: (id: string) => `${API_ROOT}/admin/announcements/${encodeURIComponent(id)}`,
  // What players reported of one another in the game, for the site's administrator: a page of them,
  // marking one resolved (POST), and taking a player out of world mode (POST).
  playerComplaints: (status: 'pending' | 'resolved', page: number) =>
    `${API_ROOT}/admin/player-reports?status=${status}&page=${page}`,
  resolveComplaint: (id: string) =>
    `${API_ROOT}/admin/player-reports/${encodeURIComponent(id)}/resolve`,
  worldRemoval: (id: string) => `${API_ROOT}/admin/players/${encodeURIComponent(id)}/world-removal`,
  // The titles the player made (GET), a new one (POST), one of them (PUT, DELETE), and the
  // requests for their review: ask (POST), take back (DELETE).
  myTitles: `${API_ROOT}/me/titles`,
  myTitle: (id: string) => `${API_ROOT}/me/titles/${encodeURIComponent(id)}`,
  myTitleReviews: (id: string) => `${API_ROOT}/me/titles/${encodeURIComponent(id)}/reviews`,
  myTitleReview: (id: string) => `${API_ROOT}/me/title-reviews/${encodeURIComponent(id)}`,
  // The people who strike in the virtual hands of recorded plays: the public ones, the versions of
  // one, the player's own (GET, POST a file; PUT or DELETE one; POST another file for one), which
  // one they use (PUT), and the requests to make one public: ask (POST), take back (DELETE).
  playerModels: (page: number, q: string) =>
    `${API_ROOT}/player-models?${new URLSearchParams({ page: String(page), ...(q && { q }) })}`,
  playerModelVersions: (hash: string, page: number) =>
    `${API_ROOT}/player-models/${hash}/versions?page=${page}`,
  myPlayerModels: `${API_ROOT}/me/player-models`,
  myPlayerModel: (hash: string) => `${API_ROOT}/me/player-models/${hash}`,
  myPlayerModelVersions: (hash: string) => `${API_ROOT}/me/player-models/${hash}/versions`,
  myPlayerModelReviews: (hash: string) => `${API_ROOT}/me/player-models/${hash}/reviews`,
  myPlayerModelReview: (id: string) => `${API_ROOT}/me/player-model-reviews/${id}`,
  chosenPlayerModel: `${API_ROOT}/me/player-model`,
  user: (id: string) => `${API_ROOT}/users/${id}`,
  userScores: (id: string, query: URLSearchParams) => `${API_ROOT}/users/${id}/scores?${query}`,
  userStats: (id: string) => `${API_ROOT}/users/${id}/stats`,
  userReport: (id: string, period: string) =>
    `${API_ROOT}/users/${id}/report?${new URLSearchParams({ period })}`,
  /** PUT follows the player, DELETE stops; both answer their Follows. */
  userFollow: (id: string) => `${API_ROOT}/users/${id}/follow`,
  userTitles: (id: string) => `${API_ROOT}/users/${id}/titles`,
  userDans: (id: string) => `${API_ROOT}/users/${id}/dans`,
  // For the title managers: every title, one of them (PUT, DELETE), the requests for review
  // that wait or were decided, and deciding one (POST).
  adminTitles: `${API_ROOT}/admin/titles`,
  adminTitle: (id: string) => `${API_ROOT}/admin/titles/${encodeURIComponent(id)}`,
  adminTitleReviews: (status: 'pending' | 'decided', page: number) =>
    `${API_ROOT}/admin/title-reviews?status=${status}&page=${page}`,
  adminTitleReview: (id: string) => `${API_ROOT}/admin/title-reviews/${encodeURIComponent(id)}`,
  // The same for the players' models.
  adminPlayerModels: (page: number, q: string) =>
    `${API_ROOT}/admin/player-models?${new URLSearchParams({ page: String(page), ...(q && { q }) })}`,
  adminPlayerModel: (hash: string) => `${API_ROOT}/admin/player-models/${hash}`,
  adminPlayerModelVersions: (hash: string) => `${API_ROOT}/admin/player-models/${hash}/versions`,
  adminPlayerModelReviews: (status: 'pending' | 'decided', page: number) =>
    `${API_ROOT}/admin/player-model-reviews?status=${status}&page=${page}`,
  adminPlayerModelReview: (id: string) => `${API_ROOT}/admin/player-model-reviews/${id}`,
  adminGrants: `${API_ROOT}/admin/grants`,
  // The rules that give a title by themselves.
  adminTitleRules: (id: string) => `${API_ROOT}/admin/titles/${encodeURIComponent(id)}/rules`,
  adminRule: (id: number) => `${API_ROOT}/admin/rules/${id}`,
  // What making a rule would do at once ({meeting, giving}), without making it.
  adminTitleRulePreview: (id: string) =>
    `${API_ROOT}/admin/titles/${encodeURIComponent(id)}/rules/preview`,
  adminDonRulePreview: (part: string, id: number) =>
    `${API_ROOT}/admin/don/items/${part}/${id}/rules/preview`,
  // The reward centre: how the items stand, who holds one, and the managers' grants.
  adminRewards: `${API_ROOT}/admin/rewards`,
  adminRewardHolders: (query: string) => `${API_ROOT}/admin/rewards/holders?${query}`,
  adminRewardGrants: `${API_ROOT}/admin/reward-grants`,
  adminRewardGrantsPage: (page: number) => `${API_ROOT}/admin/reward-grants?page=${page}`,
  adminRewardGrantPreview: `${API_ROOT}/admin/reward-grants/preview`,
  adminRewardGrant: (id: number) => `${API_ROOT}/admin/reward-grants/${id}`,
  adminRewardGrantPlayers: (id: number) => `${API_ROOT}/admin/reward-grants/${id}/players`,
  // The manage panel: user groups.
  groups: `${API_ROOT}/admin/groups`,
  groupMembers: `${API_ROOT}/admin/users`,
  findPlayers: (text: string) => `${API_ROOT}/admin/users?q=${encodeURIComponent(text)}`,
  // How much the site is visited, for its administrator: the last days of the time zone `tz`
  // (UTC when empty), their hours and the pages seen most.
  visitReport: (days: number, tz: string) =>
    `${API_ROOT}/admin/visits?days=${days}${tz ? `&tz=${encodeURIComponent(tz)}` : ''}`,
  userGroups: (id: string) => `${API_ROOT}/admin/users/${encodeURIComponent(id)}/groups`,
}
