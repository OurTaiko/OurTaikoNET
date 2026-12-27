// What may be done with 段位 courses and packs, as the pages offer it. The server decides (its
// answers have codes of their own for each of these); this only keeps the pages from offering
// what it would refuse, and says why.
import type { Dan, DanPack, DanPackInput, DanSong } from '../api/types'
import { managesSongs, type Account } from '../session'
import { sources, type SourceId } from '../source'

type Songs = readonly { chart: Pick<DanSong['chart'], 'source'> }[]

/** Whether a hidden song is kept from the viewer: it then comes without its chart and names. */
export const isSecret = (song: Pick<DanSong, 'hidden' | 'chart'>) => song.hidden && !song.chart.id

/** The sources a course's songs are of, each once, in the site's order. */
export const songSources = (songs: Songs): SourceId[] =>
  sources.map(({ id }) => id).filter((id) => songs.some((song) => song.chart.source === id))

/**
 * Whether a course may have songs of both sources: any may once the site lets them
 * (`mixedSources`), and one saved with both (`saved`) goes on being let to.
 */
export const mayMixSources = (mixedSources: boolean, saved: Songs) =>
  mixedSources || songSources(saved).length > 1

/** The sources the next song of a course may be of: either, unless it has songs and may not mix. */
export function nextSongSources(used: readonly SourceId[], mayMix: boolean): SourceId[] {
  const all = sources.map(({ id }) => id)
  return mayMix || !used.length ? all : all.filter((id) => used.includes(id))
}

/** What the viewer may do with a course. */
export function danActions(dan: Pick<Dan, 'ownerId' | 'locked' | 'fixedAt'>, user: Account | null) {
  const siteAdmin = !!user?.siteAdmin
  // In a formal pack all of it is locked, the site's administrator excepted, who changes it
  // directly; it stays fixed for as long as it is there.
  if (dan.locked)
    return { edit: siteAdmin, remove: siteAdmin, fix: false, unfix: false, changes: false }
  const keeps = siteAdmin || managesSongs(user)
  const edit = !!user && (keeps || user.id === dan.ownerId)
  return {
    edit,
    remove: edit,
    fix: edit && !dan.fixedAt,
    unfix: keeps && !!dan.fixedAt,
    /** Whether a change of its songs or conditions is asked for rather than saved. */
    changes: edit && !!dan.fixedAt,
  }
}

/** Why a locked course is locked, as a heading. */
export const lockedTitle = (dan: Pick<Dan, 'formal'>) =>
  dan.formal ? 'dans.locked' : 'dans.lockedUnpublished'

/**
 * The songs of a course whose charts changed and were not marked seen since, and the latest of
 * the changes, as the server wrote it: marking them seen sends it back.
 */
export function chartChanges(dan: Pick<Dan, 'songs'>) {
  const songs = dan.songs.flatMap((song, i) =>
    song.changedAt ? [{ song, number: i + 1, at: song.changedAt }] : [],
  )
  // Its times are finer than a Date holds. Those within one millisecond differ in their
  // digits only, which compare as they are written, the zone put aside.
  const digits = (at: string) => at.replace(/(Z|[+-]\d\d:\d\d)$/, '')
  const later = (a: string, b: string) =>
    Date.parse(a) - Date.parse(b) || (digits(a) > digits(b) ? 1 : -1)
  const latest =
    songs
      .map(({ at }) => at)
      .sort(later)
      .at(-1) ?? ''
  return { songs, latest }
}

/** Whether the viewer keeps packs, and whether a pack is theirs to change: a formal one is the
 * site's administrator's alone. */
export function packRoles(user: Pick<Account, 'siteAdmin' | 'groups'> | null) {
  const siteAdmin = !!user?.siteAdmin
  return { manages: siteAdmin || managesSongs(user), formal: siteAdmin }
}
export const mayChangePack = (pack: Pick<DanPack, 'formal'>, user: Account | null) => {
  const { manages, formal } = packRoles(user)
  return pack.formal ? formal : manages
}

/** Whether passing a pack's courses gives badges: once it is formal and published. A formal one
 * not published yet only locks its courses. */
export const givesBadges = (pack: Pick<DanPack, 'formal' | 'published'>) =>
  pack.formal && pack.published

/** As the server keeps a pack. */
export const maxPackDans = 30
export const maxPackTitle = 40
export const maxPackDescription = 200

/** A pack being written: its courses as they are, to show them. */
export type PackDraft = Omit<DanPackInput, 'dans'> & { dans: Dan[] }

const written = (texts: Record<string, string>) =>
  Object.fromEntries(
    Object.entries(texts).flatMap(([language, text]) =>
      text.trim() ? [[language, text.trim()]] : [],
    ),
  )

/** What is sent to save a draft: the texts written, and the courses by ID in their order. */
export const packInput = (draft: PackDraft): DanPackInput => ({
  title: written(draft.title),
  description: written(draft.description),
  formal: draft.formal,
  published: draft.published,
  releasedOn: draft.releasedOn,
  dans: draft.dans.map((dan) => dan.id),
})

/**
 * What is amiss with a course of a draft. `unfixed`: a pack takes only fixed courses. In a
 * formal pack `noRank`: it stands for no 段位; `rankTaken`: another course before it stands for
 * the same; `unplayable`: a song of it cannot be played now. A course that was in the formal
 * pack already may have songs that went since (`kept`), and is not held back for it. In any pack
 * `gone`: it was deleted meanwhile, not being among the courses there are (`published`, when known).
 */
export type PackProblem = 'gone' | 'unfixed' | 'noRank' | 'rankTaken' | 'unplayable'

export function packProblems(
  draft: Pick<PackDraft, 'formal' | 'dans'>,
  kept: ReadonlySet<string> = new Set(),
  published?: ReadonlySet<string>,
): Map<string, PackProblem[]> {
  const found = new Map<string, PackProblem[]>()
  const ranks = new Set<number>()
  for (const dan of draft.dans) {
    if (published && !published.has(dan.id)) {
      found.set(dan.id, ['gone'])
      continue
    }
    const problems: PackProblem[] = []
    const rank = dan.rewards.dan
    if (draft.formal) {
      if (rank === undefined) problems.push('noRank')
      else if (ranks.has(rank)) problems.push('rankTaken')
      else ranks.add(rank)
      if (!kept.has(dan.id) && dan.songs.some((song) => !song.available))
        problems.push('unplayable')
    } else if (!dan.fixedAt) problems.push('unfixed')
    if (problems.length) found.set(dan.id, problems)
  }
  return found
}

/** The courses the dojo's list may be narrowed to. */
export const danFilters = ['all', 'formal', 'other'] as const
// What they were called in an address before there were packs.
const formerFilters: Record<string, (typeof danFilters)[number]> = {
  official: 'formal',
  community: 'other',
}
/** The one an address asks for (`?show=`). */
export const danFilterOf = (show: string | null) =>
  danFilters.find((f) => f === show) ?? formerFilters[show ?? ''] ?? 'all'
