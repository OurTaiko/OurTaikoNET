// What both sites' APIs return. A site's own api/types.ts re-exports these and
// adds its Chart and User, which build on ChartBase and UserBase; the generic
// types take the site's own as their parameter.
import type { ChartResource } from '../resource-download'
import type { SourceId } from '../source'

export type Locale = 'en' | 'ja' | 'zh' | 'ko'
export type UserBase = {
  id: string
  username: string
  nickname: string
  emailVerified: boolean
  isAdmin: boolean
  preferredLanguage?: string
  avatarPath?: string
}
export type Session<U extends UserBase = UserBase> = { user: U | null; csrfToken: string }
/** A category with its published charts (a chart may be in several). */
export type Category = { id: string; title: string; genre: string; chartCount: number }
/** GET /categories: the catalog and the published charts in all. */
export type CategoryList = { items: Category[]; chartCount: number }
/** official: of the catalog; pending: named by a player and not yet used by three. */
export type TagStatus = 'pending' | 'official'
/**
 * A tag: what a song is beside its categories (東方Project, BMS…), the same for both sources.
 * names has the tag's name in the languages it has, en always (a player's tag has only that);
 * chartCount is how many published charts of the source have it.
 */
export type Tag = {
  id: string
  names: Record<string, string>
  status: TagStatus
  chartCount: number
}
/** One thing an event asks of whoever enters, and whether the viewer meets it. */
export type EventRequirement = { kind: string; met: boolean }
/**
 * GET /events: an event of the song source, as the viewer finds it. A charting event is entered
 * with a new chart (the upload's eventId). `open` is whether it can be entered now, `eligible`
 * whether the viewer meets every requirement; the server judges both again on upload.
 */
export type SiteEvent = {
  id: string
  kind: string
  name: string
  /** The holders' own words, Markdown. */
  description: string
  startsAt: string | null
  endsAt: string | null
  open: boolean
  requirements: EventRequirement[]
  eligible: boolean
  /** Whether the event takes one chart of each uploader and no more. */
  singleEntry: boolean
  /** Whether the viewer has a chart entered in it. */
  entered: boolean
  /** How many of the source's published charts are entered in it. */
  entryCount: number
}
/**
 * GET /events/{id}/entries, for the source's managers: a chart entered in the event, who
 * entered it, and the platform accounts the event asked of them as they had them bound then
 * (`bilibili`: the UID).
 */
export type EventEntry = {
  chart: {
    id: string
    title: string
    subtitle: string
    titleTranslations: Record<string, string>
    status: string
  }
  player: { id: string; nickname: string; avatarPath: string } | null
  accounts: Record<string, string>
  enteredAt: string
}
/** GET /tags: the official tags in the catalog's order, then the pending ones. */
export type TagList = { items: Tag[] }
/** A tag on a chart: how many players voted for it, and whether the viewer did. */
export type ChartTag = Pick<Tag, 'id' | 'names' | 'status'> & { count: number; mine: boolean }
/**
 * GET /charts/{id}/tags: the chart's tags, the most voted first, the tags the viewer has
 * reported there and is waiting on, and whether the viewer decides reports (a manager).
 */
export type ChartTagState = { tags: ChartTag[]; reported: string[]; canReview: boolean }

export type Side = 'single' | 'p1' | 'p2'
/**
 * One chart block: a course (Easy to Edit) on one side, as the arcade keeps a
 * single, a 1P and a 2P chart per course. The side is the block's #START:
 * plain is single, #START P1 p1, #START P2 p2.
 */
export type Difficulty = {
  /** The block's ID on the server; absent for a file that is not uploaded yet. */
  id?: number
  /** Easy, Normal, Hard, Oni or Edit. */
  course: string
  side: Side
  level: number
  maker: string
  branching?: boolean
  /**
   * The server's content hash of the block as played ("v1:" + 64 hex): the block's identity for
   * scores and 段位 courses. Null until the server has computed it; absent in the browser's own parse.
   */
  chartHash?: string | null
  /** The block's difficulty constants by route, in a chart's detail only (none until rated). */
  constants?: DifficultyConstants[]
}
/** One route's difficulty constants (定数): the main and 75/99 sub-constants and five dimensions, 0–15.5. */
export type DifficultyConstants = {
  route: 'unbranched' | 'normal' | 'expert' | 'master'
  mainConstant: number
  subConstant75: number
  subConstant99: number
  stamina: number
  handspeed: number
  burst: number
  complex: number
  rhythm: number
}
/** Title dictionaries as the TJA has them: `origin` is TITLE/SUBTITLE itself, the rest locales. */
export type TitleTexts = Partial<Record<Locale | 'origin' | 'zh_tw', string>>

/** One update of a chart (GET /charts/{id}/versions): its files replaced. */
export type ChartVersion = {
  /** 2 for the first update: a chart as published is version 1. */
  version: number
  /** What its owner wrote about the change; may be empty. */
  note: string
  /** Plays stopped being of the latest files with this update. */
  scoresReset: boolean
  createdAt: string
}
/**
 * What a chart is (README, "A chart's status"): only a published one is on show; its owners and
 * the source's managers still find the others.
 */
export type ChartStatus = 'published' | 'draft' | 'hidden' | 'hidden-by-admin'
export type ChartBase = {
  /** 32 lowercase hex digits. */
  id: string
  /** The chart's short number; GET /charts/{number} finds it too. */
  numberId: number
  /** The official song's Nijiiro ID; each names one chart. Null or absent when none. */
  nijiiroId?: number | null
  title: string
  subtitle: string
  titleTranslations: TitleTexts
  subtitleTranslations: TitleTexts
  maker: string
  bpm: number
  offset: number
  demoStart: number
  demoEnd: number
  wave: string
  difficulties: Difficulty[]
  categoryIds: string[]
  /** The official tags players put on the chart (Tag ids), the most voted first. */
  tags?: string[]
  /** The event (SiteEvent id) the chart was entered in as it was uploaded; absent for none. */
  eventId?: string
  ownerIds?: string[]
  owners?: { id: string; nickname: string; avatarPath?: string }[]
  /** Original uploader; use ownerIds for ownership. */
  ownerId: string
  /** The original uploader's name and avatar (a path under the distribution root). */
  author: string
  authorAvatarPath?: string
  description: string
  /** When it was uploaded. */
  createdAt: string
  /** When it was first published; null for a draft. */
  publishedAt: string | null
  status: ChartStatus
  /** When the chart or anything about it last changed (votes, comments, files, blocks). */
  updateAt: string
  duration: number
  tjaName: string
  audioName: string
  audioHash: string
  audioSize: number
  coverHash?: string
  /** The cover's path under the distribution root (distribution.ts), where it is read from. */
  songCoverPath?: string
  /** Transcoded background movie; absent when the chart has none. */
  movieHash?: string
  movieSize?: number
  /** Background image (BGIMAGE) as stored WebP; absent when the chart has none. */
  bgimageHash?: string
  /**
   * Lyric file (LYRICS) as stored UTF-8, and its format (lrc, srt, vtt, ass or ssa); absent when
   * the chart has none.
   */
  lyricsHash?: string
  lyricsSize?: number
  lyricsFormat?: string
  /**
   * The play backdrop the game uses for this chart (scene-presets.ts): the TJA's SCENEPRESET,
   * which the site rewrites. "" for none.
   */
  scenePreset: string
  score: number
  upvotes: number
  downvotes: number
  commentCount: number
  /** Scores of all the chart's blocks, those of replaced files too. */
  playCount: number
  /** Only filled on the signed-in detail view. */
  myVote: Vote
}
export type ChartList<C extends ChartBase = ChartBase> = {
  items: C[]
  total: number
  page: number
  pageSize: number
}

/** 1 is an upvote; -1 is a 何意味 ("what?"), which the API still counts as `downvotes`. `score` is the upvotes. */
export type Vote = -1 | 0 | 1
export type VoteResult = { score: number; upvotes: number; downvotes: number; myVote: Vote }
/** `controversial` is the most 何意味 first. */
export type CommentSort = 'top' | 'new' | 'old' | 'controversial'
export type Comment = {
  id: string
  /** The chart the comment is on, or (for a 段位 course) the course. */
  chartId?: string
  danId?: string
  danTitle?: Record<string, string>
  parentId: string | null
  depth: number
  authorId: string
  author: string
  authorAvatarPath?: string
  body: string
  createdAt: string
  editedAt: string | null
  deleted: boolean
  removed: boolean
  score: number
  upvotes: number
  downvotes: number
  myVote: Vote
  replyCount: number
  replies: Comment[]
}
export type CommentPage = {
  items: Comment[]
  total: number
  commentCount: number
  page: number
  pageSize: number
  sort: CommentSort
}
export type CommentThread = { item: Comment; sort: CommentSort }
export type CommentList = { items: Comment[]; total: number; page: number; pageSize: number }

export type NotificationKind =
  | 'comment_reply'
  | 'chart_comment'
  | 'chart_upvotes'
  | 'dan_comment'
  | 'dan_upvotes'
  | 'comment_upvotes'
  | 'comment_removed'
  | 'chart_removed'
  | 'dan_change_result'
  | 'dan_chart_changed'
export type AppNotification = {
  id: string
  // Unknown future kinds still render with a generic message.
  kind: NotificationKind | (string & {})
  createdAt: string
  read: boolean
  actor: { id: string; nickname: string; avatarPath?: string } | null
  /** The song, by its ID: useChartTitle names it. */
  chart: { id: string } | null
  dan: { id: string; title: Record<string, string> } | null
  comment: { id: string; parentId: string | null; excerpt: string } | null
  data: {
    upvotes?: number
    /** upload_result: outcome of an upload the user did not wait for. */
    status?: 'published' | 'updated' | 'failed' | (string & {})
    title?: string
    code?: string
    failedFiles?: { file: string; code: string }[]
    /** chart_removed: the rule the chart broke, and the managers' note, beside its title. */
    reason?: string
    note?: string
    /** playlist_removed: the deleted playlist's name. */
    name?: string
    /** dan_change_result: whether the change was approved, and the manager's reply. */
    approved?: boolean
    reply?: string
    /** dan_chart_changed: which song of the course, from 1, and the chart it plays. */
    song?: number
    source?: SourceId
    chartId?: string
  } & Record<string, unknown>
}
/** An invitation as the chart's owners see it, kept after it is answered. */
export type Collaboration = {
  id: string
  status: 'pending' | 'accepted' | 'declined' | 'revoked'
  createdAt: string
  /** When it was answered or revoked. */
  respondedAt: string | null
  inviter: { id: string; nickname: string; avatarPath?: string }
  recipient: { id: string; nickname: string; avatarPath?: string }
  /** The owner who revoked it, when revoked. */
  revokedBy: { id: string; nickname: string; avatarPath?: string } | null
}
export type CollaborationHistory = { items: Collaboration[] }
export type NotificationPage = {
  items: AppNotification[]
  total: number
  unread: number
  page: number
  pageSize: number
}
export type NotificationSetting = { kind: NotificationKind | (string & {}); enabled: boolean }

/** One play, as every list and page of plays gives it. */
export type Score = {
  id: string
  userId: string
  songId: string
  /** The block that was played; `course` and `side` describe it. */
  difficultyId: number
  course: string
  side: Side
  good: number
  ok: number
  bad: number
  score: number
  drumroll: number
  max_combo: number
  /** The crown: 0 none, 1 cleared, 2 full combo, 3 all good. */
  ClearStatus: number
  /** [良, 可] of the Ad-Libs hit, and the mines hit; zero for plays from before they were kept. */
  adlib: [number, number]
  mines: number
  /** False once the song's files were replaced after the play: it is ranked nowhere. */
  isLatest: boolean
  submittedAt: string
  /** The play's recording is kept. */
  hasReplay: boolean
  /** The recording can be watched: the files it was played on are there, replaced or not. */
  replayPlayable: boolean
  /** The play was one of two made together: on one machine, or `remote`, on a machine each. */
  twoPlayer: boolean
  remote: boolean
  /**
   * The rank against the block's kiwami line: 0 none, 1–6 白粋 to 紫雅, 7 極; null for a play
   * the site did not work out.
   */
  scoreRank: number | null
}
export type LeaderboardEntry = Score & {
  nickname: string
  avatarPath?: string
  rank: number
}
/**
 * A play's recording as it was made, and the `files` it was made on, whatever the chart has now.
 * Null when they are gone.
 */
export type ScoreReplay = {
  score: Score
  nickname: string
  avatarPath?: string
  replay: unknown
  files: { tja: ChartResource; audio: ChartResource } | null
}
/** The play options a version 2 recording keeps: the speed in tenths, あべこべ, ドロン, ランダム. */
export type PlayOptions = {
  speed: number
  inverse: boolean
  display: boolean
  /** 0 off, 1 きまぐれ, 2 でたらめ. */
  random: number
}
/** A player's place in a play by two: 1 (1P) on the upper lane, 2 (2P) on the lower. */
export type Seat = 1 | 2
type ScorePlayer = { id: string; nickname: string; avatarPath: string }
/** A play with where it stands (GET /scores/{id}): what the play's own page shows. */
export type ScoreDetail = {
  score: Score
  player: ScorePlayer
  /** Null for a play by one; absent, as `partner` is, from a backend that does not know plays by two. */
  seat?: Seat | null
  /**
   * The play made together with this one, `level` its own block's. Null for a play by one, and
   * while the other player's score is not there: it has not come in, or was deleted.
   */
  partner?: { seat: Seat; score: Score; level: number; player: ScorePlayer } | null
  /** The song, as much as names it; `level` is the played block's. */
  chart: Pick<
    ChartBase,
    'id' | 'title' | 'subtitle' | 'titleTranslations' | 'subtitleTranslations' | 'songCoverPath'
  > & { level: number }
  options: PlayOptions | null
  /** The play's place on its block's leaderboard; null for a play that is not on it. */
  rank: number | null
  /** How many players the block's leaderboard has. */
  players: number
  /** This is the play the leaderboard shows of the player; `bestScoreId` is that play. */
  personalBest: boolean
  bestScoreId: string | null
  /** The player's plays of the block, those of replaced files too. */
  playCount: number
  /** The leaderboard's rows around the play, itself among them; empty when `rank` is null. */
  neighbors: LeaderboardEntry[]
}
/** A player's plays on the source (GET /users/{id}/scores), each with its song and level. */
export type UserScores = {
  items: (Score & {
    title: string
    titleTranslations: TitleTexts
    level: number
    /** In the best view: the best crown among the block's plays, and how many there are. */
    bestClearStatus?: number
    playCount?: number
  })[]
  total: number
  page: number
  pageSize: number
}
export type Leaderboard = {
  songId: string
  /** The ranked chart block; `course` and `side` describe it. */
  difficultyId: number
  course: string
  side: string
  items: LeaderboardEntry[]
  total: number
  page: number
  pageSize: number
}

/** What a player did on all sources together. */
export type PlayerTotals = {
  firstLoginAt: string | null
  lastActiveAt: string | null
  /** Published charts the player uploaded. */
  chartCount: number
  scoreCount: number
  commentCount: number
  karma: number
  /** Public playlists only. */
  playlistCount: number
}
export type PublicUser = PlayerTotals & {
  id: string
  nickname: string | null
  avatarPath?: string
}
export type UserDirectory = {
  items: PublicUser[]
  total: number
  page: number
  pageSize: number
  profilesAvailable: boolean
}

/** System playlists are computed by the server: no owner, read-only. */
export type Playlist<C extends ChartBase = ChartBase> = {
  id: string
  name: string
  description: string
  public: boolean
  system: boolean
  categoryId: string
  genre: string
  /** The play backdrop the game uses for songs opened from it (scene-presets.ts); "" for none. */
  scenePreset: string
  ownerId?: string
  owner: { id: string; nickname: string; avatarPath?: string } | null
  coverHash?: string
  /** As ChartBase.songCoverPath. */
  songListCoverPath?: string
  chartCount: number
  favoriteCount: number
  favorited: boolean
  createdAt: string | null
  updatedAt: string | null
  /** Only in the viewer's own list when it asks about one chart. */
  containsChart?: boolean
  /** Only in the detail response, in playlist order. */
  charts?: C[]
}
export type PlaylistPage<C extends ChartBase = ChartBase> = {
  items: Playlist<C>[]
  total: number
  page: number
  pageSize: number
}
export type MyPlaylists<C extends ChartBase = ChartBase> = {
  owned: Playlist<C>[]
  favorites: Playlist<C>[]
  maxPlaylists: number
  maxItems: number
}

// 段位 courses (OurTaikoPlay's course format, as GET /api/v2/dans returns them). They are the
// site's, of no song source; each of their songs names the source it is from.
export type DanExamType = 'gauge' | 'good' | 'ok' | 'bad' | 'hits' | 'score' | 'combo' | 'rolls'
export type DanExam = {
  type: DanExamType
  range: 'more' | 'less'
  // [red] or [red, gold] for the course, or one such (or null) per song.
  value: number[] | (number[] | null)[]
}
export type DanSong = {
  /** The block the course plays: a chart of a song source, a course and a side. */
  chart: {
    source: SourceId
    id: string
    course: 'Easy' | 'Normal' | 'Hard' | 'Oni' | 'Edit'
    side: Side
  }
  title: string
  subtitle: string
  titleTranslations: TitleTexts
  subtitleTranslations: TitleTexts
  /**
   * A hidden song is blank (no chart ID, no names) for everyone but the course's maker and the
   * administrators; the course, side and level stay.
   */
  hidden: boolean
  level: number
  /**
   * False once the block's content changed or went, until the maker picks a block again. In a
   * locked course, which goes on with its charts, whether the block is there.
   */
  valid: boolean
  /** Valid and the chart still published: the game may challenge it. */
  available: boolean
  /**
   * For the site's administrator: when the block's content last changed or went while the course
   * was locked, until they mark it seen. Null for anyone else.
   */
  changedAt: string | null
}
export type Dan = {
  id: string
  title: Record<string, string>
  color: number
  /** Six capital letters or digits, unique on the server: the game's 外伝 entry takes it. */
  code: string
  songs: DanSong[]
  exams: DanExam[]
  /** The 段位 it stands for. What passing it gives besides is given by rule. */
  rewards: { dan?: number }
  /** The published packs it is in. */
  packs: { id: string; title: Record<string, string>; formal: boolean }[]
  /** It is in a published formal pack: passing it gives the badge of its 段位. */
  formal: boolean
  /**
   * It is in a formal pack, published or not: all of it is locked, for everyone but the site's
   * administrator. Locked and not `formal`, its pack is still to come and it gives no badge yet.
   */
  locked: boolean
  /**
   * When the course was fixed: its songs and conditions then change only by a request a manager
   * of either source approves (DanChange), which leaves this as it is. Null: not fixed. Only a
   * fixed course is named by a rule that gives items for passing it, or put in a pack.
   */
  fixedAt: string | null
  ownerId: string
  owner: string
  createdAt: string
  updatedAt: string
  score: number
  upvotes: number
  downvotes: number
  commentCount: number
  /** Only filled on the detail page. */
  myVote: Vote
}
export type DanInput = {
  title: Record<string, string>
  color: number
  /** Chosen on creation; left out for a random one. */
  code?: string
  songs: { source: SourceId; chartId: string; course: string; side: string; hidden: boolean }[]
  exams: DanExam[]
  rewards: { dan?: number }
}
/** Every published course. mixedSources: a course may take songs of both sources. */
export type DanList = { dans: Dan[]; mixedSources: boolean }
/** A set of courses shown together, in its own order. */
export type DanPack = {
  id: string
  title: Record<string, string>
  description: Record<string, string>
  /** Passing a course of it gives the badge of the course's 段位. */
  formal: boolean
  /** One that is not published is told only to those who manage packs. */
  published: boolean
  /** YYYY-MM-DD; packs are listed the newest first by it. */
  releasedOn: string
  createdAt: string
  updatedAt: string
  dans: Dan[]
}
/** What a pack is saved as: the whole of it, its courses by ID in their order. */
export type DanPackInput = Pick<
  DanPack,
  'title' | 'description' | 'formal' | 'published' | 'releasedOn'
> & { dans: string[] }
/** A request to change a fixed course's songs and conditions (POST /dans/{id}/changes). */
export type DanChange = {
  id: string
  courseId: string
  userId: string
  /** The songs as asked for, named as the charts are now. */
  songs: DanSong[]
  exams: DanExam[]
  request: string
  status: 'pending' | 'approved' | 'returned' | 'withdrawn'
  reviewerId: string | null
  reply: string
  createdAt: string
  decidedAt: string | null
}
/** A request in the managers' queue, with its course as it is now. */
export type DanChangeReview = DanChange & { course: Dan }
