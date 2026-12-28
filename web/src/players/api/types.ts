import type { TitleLayers } from '@sitekit/nameplate-layers'
import type { PlayerTotals, TitleTexts } from '@sitekit/api/types'
import type { ModelFile, PlayerModel } from '@sitekit/player-model'

export type { PlayerTotals }

export type User = {
  id: string
  username: string
  nickname: string
  emailVerified: boolean
  avatarPath?: string
  preferredLanguage?: string
  // Keeps the title catalog (the TITLE_MANAGER group).
  isAdmin: boolean
  // The account center's administrator of the site: manages it, players' groups included.
  siteAdmin: boolean
  // The user groups the player is in.
  groups: string[]
}
export type Group = { name: string; bit: number; about: string }
// A player as the manage panel lists them. username is the account center's login name and
// is there only when the player was found by typing it.
export type GroupMember = {
  id: string
  username?: string
  nickname: string
  avatarPath: string
  groups: string[]
  bits: number
}
export type Session = { user: User | null; csrfToken: string }

export type Title = {
  id: string
  name: string
  nameTranslations: Record<string, string>
  description: string
  // The band of six that game versions released before the layers draw.
  style: string
  // How a nameplate wearing it looks: items of the public nameplate set.
  layers: TitleLayers
  // private: its maker's alone, changed as they like. public: in the catalog, given by what the
  // title managers set, and changed only by a review.
  visibility: 'private' | 'public'
  // How it is obtained, in the words of the title manager who made it public.
  obtain: string
  // The player who made it; null for the titles the title managers make themselves.
  ownerId: string | null
}
/**
 * A part titles are made of: a band, an effect over it or an icon on its end. `id` is its number;
 * a title's layers name it `<type>/<name>`, which never change. A title is made only of the
 * player's parts; the AI plate's are cut for another shape. Its picture is
 * `nameplate/items/<hash>.otanim`.
 */
export type TitlePart = {
  id: number
  type: 'band' | 'effect' | 'icon'
  name: string
  kind: 'player' | 'ai'
  source: 'arcade' | 'custom'
  nameTranslations: Record<string, string>
  hash: string
}
/** A look a title's maker starts from, under its name; `kind` as a part's. */
export type TitlePreset = {
  id: number
  name: string
  kind: 'player' | 'ai'
  layers: TitleLayers
}
export type TitleParts = { items: TitlePart[]; presets: TitlePreset[] }
/** A title in a list: with how many hold it, its maker's nickname and whether a review waits. */
export type ListedTitle = Title & { holders: number; ownerName: string; pending: boolean }
/**
 * A maker's request that the title managers review a title: to make a private one public
 * (publish) or to change a public one (change). It holds the title as asked for.
 */
export type Review = {
  id: string
  titleId: string
  userId: string
  kind: 'publish' | 'change'
  name: string
  nameTranslations: Record<string, string>
  description: string
  layers: TitleLayers
  /** What the maker tells the managers: how the title should be obtained, what a change is for. */
  request: string
  status: 'pending' | 'approved' | 'returned' | 'withdrawn'
  /** What the manager who decided answered. */
  reply: string
  createdAt: string
  decidedAt: string | null
}
/** A title the player made, with the latest request for its review. */
export type OwnTitle = ListedTitle & { review: Review | null }
export type MyTitles = { titles: OwnTitle[]; limit: number; used: number }
/** A review as the title managers see it: who asked, who decided, and the title as it is now. */
export type QueuedReview = Review & { userName: string; reviewerName: string; title: Title }
export type ReviewPage = { items: QueuedReview[]; total: number; page: number; pageSize: number }
/** A file a model has or had; any of them may be used. */
export type ModelVersion = ModelFile & {
  number: number
  /** What whoever uploaded it says is new. */
  note: string
  /** private: its model is private, or was until after this version was replaced. */
  visibility: 'private' | 'public'
  users: number
  uploaderId: string
  uploaderName: string
  createdAt: string
}
/**
 * A player's request that the title managers make their private model public, or give their
 * public one another file.
 */
export type ModelReview = Pick<
  Review,
  'id' | 'userId' | 'request' | 'status' | 'reply' | 'createdAt' | 'decidedAt'
> & {
  modelHash: string
  kind: 'publish' | 'update'
  /** The file an update asks for; null once it was returned or withdrawn. */
  file: ModelFile | null
}
export type OwnModel = PlayerModel & { review: ModelReview | null }
/** The models the player uploaded, and the one they use (null: the one who comes with the player). */
export type MyModels = {
  models: OwnModel[]
  used: number
  limit: number
  chosen: PlayerModel | null
}
export type QueuedModelReview = ModelReview & {
  userName: string
  reviewerName: string
  model: PlayerModel
}
// gold colours the emblem's text (verdict 4–6); combo picks its ring like a song's crown:
// 0 silver, 1 gold (full combo), 2 rainbow (all good).
export type DanBadge = {
  index: number
  verdict: number
  gold: boolean
  combo: 0 | 1 | 2
  achievedAt: string
}
export type Nameplate = {
  userId: string
  nickname: string
  avatarPath: string
  title: Title | null
  dan: DanBadge | null
  showDan: boolean
}
export type Source = { id: string; name: string; site: string }
/** Who follows a player, whom they follow, and whether the viewer follows them. */
export type Follows = { followers: number; following: number; followed: boolean }
export type PublicProfile = {
  user: PlayerTotals & { id: string; nickname: string; avatarPath: string }
  /** Absent from a backend that does not know following yet. */
  follows?: Follows
  nameplate: Nameplate
  sources: Source[]
  profilesAvailable: boolean
  /** False when the player's numbers could not be added up: their zeros mean nothing. */
  totalsAvailable: boolean
}

export type Course = 'Easy' | 'Normal' | 'Hard' | 'Oni' | 'Edit'
/** A chart block played in a report's period: how often, and the best of those plays. */
export type ReportBlock = {
  source: string
  chartId: string
  title: string
  titleTranslations: TitleTexts
  course: Course
  side: 'single' | 'p1' | 'p2'
  level: number
  plays: number
  best: number
  ClearStatus: number
}
/** GET /users/{id}/report?period=: a player's month (2026-11) or year (2026), in UTC. */
export type PlayerReport = Crowns & {
  period: string
  plays: number
  /** Days with a play. */
  days: number
  /** The blocks played most, five at most. */
  top: ReportBlock[]
  sources: (Crowns & { id: string; plays: number; error?: string })[]
}
/** Chart blocks by the best clear reached on them; all good is also among the two before it. */
export type Crowns = { blocks: number; cleared: number; fullCombo: number; allGood: number }
/** GET /users/{id}/stats: a player's plays on every source, summed up. */
export type PlayerStats = Crowns & {
  plays: number
  /** Hardest first; only star levels with a play. */
  levels: (Crowns & { level: number })[]
  /** The last 30 days (UTC), oldest first, each of them. */
  days: { date: string; plays: number }[]
  sources: (Crowns & { id: string; plays: number; error?: string })[]
}
export type ScoreRow = {
  id: string
  songId: string | number
  /** The block within this source, supplied by the merged scores endpoint. */
  difficultyId?: number
  course: Course
  side: 'single' | 'p1' | 'p2'
  good: number
  ok: number
  bad: number
  score: number
  drumroll: number
  max_combo: number
  ClearStatus: number
  isLatest: boolean
  submittedAt: string
  title: string
  titleTranslations: Record<string, string>
  level: number
  bestClearStatus?: number
  playCount?: number
  source: string
  chartUrl: string
  /** The play's own page on its source. */
  scoreUrl: string
  /** The play's recording is kept. */
  hasReplay: boolean
  /** The recording can be watched: the files it was played on are there, replaced or not. */
  replayPlayable: boolean
  /** The play was one of two made together: on one machine, or `remote`, on a machine each. */
  twoPlayer: boolean
  remote: boolean
}
/** Something a player just did: a play they cleared, or a chart they uploaded. */
export type Activity = {
  kind: 'score' | 'upload'
  at: string
  source: string
  /** nickname and avatarPath are empty while the site has none for the player. */
  user: { id: string; nickname: string; avatarPath: string }
  chart: { id: string; title: string; titleTranslations: Record<string, string> }
  /** The play of a 'score'. */
  play?: {
    id: string
    course: Course
    side: 'single' | 'p1' | 'p2'
    level: number
    score: number
    clearStatus: number
  }
}
export type ScoreView = 'best' | 'all'
export type ScoreSort = 'level' | 'score' | 'recent'
export type ScorePage = {
  items: ScoreRow[]
  total: number
  page: number
  pageSize: number
  view: ScoreView
  sort: ScoreSort
  sources: (Source & { count: number; truncated: boolean; error?: string })[]
}
// A rule that gives an item by itself (the backend's internal/rewards/rules). Which fields are
// set goes by kind; a category rule without a count asks for every song of the category.
export type RewardRule = {
  id: number
  // The item it gives: a title (titleId), or a part of the Don and its number.
  item: 'title' | 'don_item'
  titleId: string | null
  donPart: 'cos' | 'head' | 'body' | 'puchi' | 'paint' | 'background' | null
  donItem: number | null
  kind:
    | 'chart_clear'
    | 'category_clear'
    | 'dan_clear'
    | 'site_login'
    | 'game_login'
    | 'charts_uploaded'
    | 'battle_boss'
  source: 'fanmade' | 'official' | null
  chartId: string | null
  chart: {
    id: string
    title: string
    titleTranslations: Record<string, string>
    gone: boolean
  } | null
  /** A dan_clear rule's 段位 course. It is met only while the course is there and fixed. */
  danId: string | null
  dan: {
    id: string
    title: Record<string, string>
    code: string
    fixed: boolean
    gone: boolean
  } | null
  category: string | null
  /** The courses that count for a chart or category rule, from the lowest; none: any course. */
  courses: Course[]
  // The lowest crown that counts: 1 cleared, 2 full combo, 3 all good. For dan_clear, the lowest
  // verdict: 1–3 red, 4–6 gold, each a pass, with full combo, with all good.
  clear: number | null
  count: number | null
  /** A battle_boss rule's 演奏バトル series (the game's id) and the stage whose boss is beaten. */
  series: string | null
  stage: number | null
}
// Each source's category IDs, in the order of their bits: what a category rule may name.
export type RuleCategories = Record<string, string[]>
export type HeldTitle = { title: Title; grantedAt: string; service: string; courseTitle: string }
export type AwardRecord = {
  service: string
  courseTitle: string
  official: boolean
  verdict: number
  dan: number | null
  createdAt: string
}
export type Dans = { badges: DanBadge[]; history: AwardRecord[] }

// How much the site is visited (the backend's internal/visits), in the time zone asked for.
// Over more than one day, visitors is the sum of each day's.
export type VisitCount = { views: number; visitors: number }
export type VisitDay = VisitCount & { day: string }
export type VisitReport = {
  /** The time zone the days and hours are of (UTC when none was asked for). */
  zone: string
  total: VisitCount
  today: VisitCount
  /** The first day counted (YYYY-MM-DD); empty when nothing has been. */
  since: string
  /** Oldest first, today last, with the days nobody came. */
  days: VisitDay[]
  /** The views made in each hour of the day (0 to 23) over those days. */
  hours: number[]
  pages: { page: string; views: number }[]
  /**
   * The countries the views of those days came from, most views first: the country's two
   * letters (ISO 3166-1), its views and the different addresses they came from. The country
   * "" is the unknown one, which also holds the views made before addresses were kept.
   */
  countries: { country: string; views: number; addresses: number }[]
  /**
   * The site's addresses the views of those days were seen at (its own and those of
   * APP_OTHER_ORIGINS, such as the one in mainland China), most views first: the host name, its
   * views and the different addresses they came from. The site "" holds the views it is not
   * known of (made between the second address opening and its being kept).
   */
  sites: { site: string; views: number; addresses: number }[]
}

// The playlists the home page recommends, in the order shown. Each names a public playlist of a
// song source by its id there; what the playlist is, its source says. `note` is the
// administrator's line about it, empty for none.
export type FeaturedPlaylist = { source: string; playlistId: string; note: string }
export type FeaturedPlaylists = { items: FeaturedPlaylist[]; max: number }

// What the site's administrator has to tell every visitor: a title and a text of plain lines
// (empty when the title says it all). Pinned ones are shown first, then the newest.
export type Announcement = {
  id: string
  title: string
  body: string
  pinned: boolean
  publishedAt: string
  /** How many comments are under it, replies among them. */
  commentCount: number
}
/** What the administrator writes of one. */
export type AnnouncementDraft = Pick<Announcement, 'title' | 'body' | 'pinned'>

// The reward centre (the backend's package grants).

/** Something the managers give: a title, or a part of the 3D Don by its kind and number. */
export type RewardRef =
  | { kind: 'title'; titleId: string }
  | { kind: 'don_item'; part: NonNullable<RewardRule['donPart']>; id: number }

/** How an item stands: how many hold it, how many rules give it, whether a part is locked. */
export type RewardStanding = RewardRef & { holders: number; rules: number; locked: boolean }

/** A rule's conditions, as a request gives them. */
export type RuleCondition = {
  kind: RewardRule['kind']
  source?: 'fanmade' | 'official'
  chartId?: string
  danId?: string
  category?: string
  /** The courses that count; left out, none or all five: any course. */
  courses?: string[] | null
  clear?: number
  count?: number
  series?: string
  stage?: number
}

/** Whom a grant is for. */
export type GrantAudience =
  | { kind: 'players'; players: string[] }
  | { kind: 'everyone' }
  | { kind: 'holders'; item: RewardRef }
  | { kind: 'condition'; condition: RuleCondition }

export type GrantPreview = { players: number; items: { give: number; skip: number }[] }

type Person = { id: string; nickname: string; avatarPath: string }

/** One act of a manager giving, as it is looked back at. */
export type RewardGrant = {
  id: number
  /** `id` is the manager's, or the name of the migration that gave. */
  createdBy: Person
  createdAt: string
  note: string
  audience: GrantAudience['kind']
  audienceDetail: { item?: RewardRef; condition?: RuleCondition }
  items: RewardRef[]
  /** How many players got each of `items`. */
  given: number[]
  players: number
  notify: boolean
  revokedAt: string | null
}

/** What one rule has given so far; `gone` once the rule was deleted. */
export type RuleGiven = {
  ruleId: number
  kind: RewardRule['kind'] | ''
  item: RewardRef
  count: number
  first: string
  last: string
  gone: boolean
}

export type RewardGrantPage = {
  grants: RewardGrant[]
  total: number
  page: number
  pageSize: number
  rules: RuleGiven[]
}

/** A player a grant gave something: which of its items, and which they still have by it. */
export type GrantReceiver = Person & { items: number[]; kept: number[] }

/** A player who holds an item, and how they came to. */
export type RewardHolder = Person & {
  since: string
  how: 'grant' | 'rule' | 'dan' | 'lock' | 'other'
  grantId: number | null
  audience: GrantAudience['kind'] | null
  note: string | null
  ruleId: number | null
  wearing: boolean
}

export type RewardHolderPage = {
  holders: RewardHolder[]
  total: number
  pageSize: number
  wearing: number
}
