import { describe, expect, it } from 'vitest'
import type { Dan } from '../api/types'
import type { Account } from '../session'
import {
  chartChanges,
  danActions,
  mayMixSources,
  givesBadges,
  lockedTitle,
  mayChangePack,
  nextSongSources,
  outsidePacks,
  packInput,
  packProblems,
  packRoles,
  songSources,
  type PackDraft,
} from './rules'

const account = (fields: Partial<Account>) => ({ id: 'u', groups: [], ...fields }) as Account
const maker = account({ id: 'maker' })
const keeper = account({ groups: ['FANMADE_MANAGER'] })
const siteAdmin = account({ siteAdmin: true })

const course = (id: string, fields: Partial<Dan> = {}) =>
  ({
    id,
    ownerId: 'maker',
    fixedAt: '2026-10-01T00:00:00Z',
    formal: false,
    locked: false,
    rewards: {},
    songs: [{ available: true, chart: { source: 'official' } }],
    ...fields,
  }) as unknown as Dan

describe('the sources the next song may be of', () => {
  const songs = (...of: ('fanmade' | 'official')[]) => of.map((source) => ({ chart: { source } }))
  it('is either for the first song', () => {
    expect(nextSongSources(songSources([]), false)).toEqual(['fanmade', 'official'])
  })
  it('is the one of the songs there are while a course may not mix them', () => {
    expect(nextSongSources(songSources(songs('official', 'official')), false)).toEqual(['official'])
  })
  it('is either once courses may mix them', () => {
    expect(nextSongSources(songSources(songs('official')), true)).toEqual(['fanmade', 'official'])
  })
  // As the server takes it: what counts is the course as it was saved.
  it('is either in a course saved with both, whichever songs are left of it', () => {
    const mix = mayMixSources(false, songs('official', 'fanmade'))
    expect(nextSongSources(['official'], mix)).toEqual(['fanmade', 'official'])
    expect(mayMixSources(false, songs('official', 'official'))).toBe(false)
    expect(mayMixSources(true, [])).toBe(true)
  })
})

describe('what may be done with a course', () => {
  const none = { edit: false, remove: false, fix: false, unfix: false, changes: false }
  // Locked alone: the pack is not published, and it is locked already.
  it('is nothing in a formal pack, for its maker and the managers alike', () => {
    const locked = course('d', { locked: true })
    expect(danActions(locked, maker)).toEqual(none)
    expect(danActions(locked, keeper)).toEqual(none)
    expect(danActions(locked, null)).toEqual(none)
  })
  it("is the site administrator's there, directly rather than by request", () => {
    expect(danActions(course('d', { locked: true }), siteAdmin)).toEqual({
      ...none,
      edit: true,
      remove: true,
    })
  })
  it("is its maker's elsewhere, by request once its songs are fixed", () => {
    expect(danActions(course('d', { fixedAt: null }), maker)).toEqual({
      ...none,
      edit: true,
      remove: true,
      fix: true,
    })
    expect(danActions(course('d'), maker)).toEqual({
      ...none,
      edit: true,
      remove: true,
      changes: true,
    })
    expect(danActions(course('d'), account({ id: 'other' }))).toEqual(none)
  })
  it("is the managers' of either source, who may also unfix it", () => {
    expect(danActions(course('d'), keeper)).toMatchObject({ edit: true, unfix: true })
  })
})

it('lists below the packs the courses that are in none, formal or not', () => {
  const pack = { id: 'p', title: { zh: '包' }, formal: false } as Dan['packs'][number]
  const dans = [
    course('alone', { packs: [] }),
    course('ordinary', { packs: [pack] }),
    course('formal', { packs: [{ ...pack, formal: true }], formal: true, locked: true }),
    // Of a formal pack not published yet: locked already, but shown in no pack.
    course('prepared', { packs: [], locked: true }),
  ]
  expect(outsidePacks(dans).map(({ id }) => id)).toEqual(['alone', 'prepared'])
})

describe('the chart changes of a locked course', () => {
  const songs = (...at: (string | null)[]) => ({
    songs: at.map((changedAt) => ({ changedAt })) as Dan['songs'],
  })
  it('are its songs told to have changed, by their number', () => {
    const { songs: found } = chartChanges(songs(null, '2026-12-01T00:00:00Z'))
    expect(found.map(({ number }) => number)).toEqual([2])
    expect(chartChanges(songs(null)).songs).toEqual([])
  })
  it('are seen up to the latest, as the server wrote it to the microsecond', () => {
    const latest = (...at: string[]) => chartChanges(songs(...at)).latest
    expect(latest('2026-12-02T00:00:00Z', '2026-12-01T00:00:00Z')).toBe('2026-12-02T00:00:00Z')
    expect(latest('2026-12-01T00:00:00.1234Z', '2026-12-01T00:00:00.123401Z')).toBe(
      '2026-12-01T00:00:00.123401Z',
    )
    expect(latest('2026-12-01T00:00:00.0001Z', '2026-12-01T00:00:00Z')).toBe(
      '2026-12-01T00:00:00.0001Z',
    )
    // Written in two zones, the later moment is the one with the smaller digits.
    expect(latest('2026-12-01T09:00:00+09:00', '2026-12-01T00:00:01Z')).toBe('2026-12-01T00:00:01Z')
  })
})

describe('packs', () => {
  it('are kept by the managers of either source, the formal ones by the administrator', () => {
    expect(packRoles(maker)).toEqual({ manages: false, formal: false })
    expect(packRoles(keeper)).toEqual({ manages: true, formal: false })
    expect(packRoles(siteAdmin)).toEqual({ manages: true, formal: true })
    expect(mayChangePack({ formal: false }, keeper)).toBe(true)
    expect(mayChangePack({ formal: true }, keeper)).toBe(false)
    expect(mayChangePack({ formal: true }, siteAdmin)).toBe(true)
  })

  it('give badges once formal and published', () => {
    expect(givesBadges({ formal: true, published: true })).toBe(true)
    expect(givesBadges({ formal: true, published: false })).toBe(false)
    expect(givesBadges({ formal: false, published: true })).toBe(false)
    expect(lockedTitle({ formal: true })).toBe('dans.locked')
    expect(lockedTitle({ formal: false })).toBe('dans.lockedUnpublished')
  })

  it('are sent with the texts written and the courses by ID, in order', () => {
    const draft: PackDraft = {
      title: { zh: ' 段位道场 2027 ', en: '  ', ja: '' },
      description: { zh: '' },
      formal: true,
      published: false,
      releasedOn: '2027-04-01',
      dans: [course('b'), course('a')],
    }
    expect(packInput(draft)).toEqual({
      title: { zh: '段位道场 2027' },
      description: {},
      formal: true,
      published: false,
      releasedOn: '2027-04-01',
      dans: ['b', 'a'],
    })
  })

  it('take only fixed courses, and a formal one fixes them itself', () => {
    const dans = [course('loose', { fixedAt: null, rewards: { dan: 1 } })]
    expect(packProblems({ formal: false, dans }).get('loose')).toEqual(['unfixed'])
    expect(packProblems({ formal: true, dans }).size).toBe(0)
  })

  it('no longer take a course that was deleted, whose dan another may have', () => {
    const dans = [
      course('deleted', { rewards: { dan: 1 } }),
      course('instead', { rewards: { dan: 1 } }),
    ]
    const published = new Set(['instead'])
    expect([...packProblems({ formal: true, dans }, new Set(['deleted']), published)]).toEqual([
      ['deleted', ['gone']],
    ])
  })

  it('take one playable course for each dan when formal', () => {
    const gone = [{ available: false }] as Dan['songs']
    const dans = [
      course('first', { rewards: { dan: 1 } }),
      course('second', { rewards: { dan: 1 } }),
      course('unranked'),
      course('gone', { rewards: { dan: 2 }, songs: gone }),
      course('kept', { rewards: { dan: 3 }, songs: gone }),
    ]
    expect(packProblems({ formal: false, dans }).size).toBe(0)
    // One in the pack already is not held back when a song of it goes.
    expect(Object.fromEntries(packProblems({ formal: true, dans }, new Set(['kept'])))).toEqual({
      second: ['rankTaken'],
      unranked: ['noRank'],
      gone: ['unplayable'],
    })
  })
})
