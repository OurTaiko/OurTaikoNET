import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from './api/request'
import en from './locales/en.json'
import ja from './locales/ja.json'
import ko from './locales/ko.json'
import zh from './locales/zh-Hans.json'
import {
  Reporter,
  defaultInterval,
  leastGap,
  placeOf,
  sessionName,
  type Place,
  type Reported,
} from './presence'

const chart = '0123456789abcdef0123456789abcdef'

describe('what a page is, as a presence tells it', () => {
  it('is a chart’s page, with the chart, on a source', () => {
    expect(placeOf('fanmade', `/charts/${chart}`)).toEqual({
      activity: 'viewing_chart',
      source: 'fanmade',
      chartId: chart,
    })
    expect(placeOf('official', `/charts/${chart}/comments/12`)).toEqual({
      activity: 'viewing_chart',
      source: 'official',
      chartId: chart,
    })
  })
  it('names no chart the address names by its number', () => {
    expect(placeOf('official', '/charts/1024')).toEqual({ activity: 'viewing_chart' })
  })
  it('is not looking at a chart while changing it', () => {
    expect(placeOf('fanmade', `/charts/${chart}/edit`)).toEqual({ activity: 'browsing' })
    expect(placeOf('fanmade', `/charts/${chart}/update`)).toEqual({ activity: 'browsing' })
    expect(placeOf('fanmade', '/charts')).toEqual({ activity: 'browsing' })
  })
  it('is the editor at /edit, and any other page is only the website', () => {
    expect(placeOf('', '/edit')).toEqual({ activity: 'editing' })
    expect(placeOf('', '/')).toEqual({ activity: 'browsing' })
    expect(placeOf('', '/players/abc')).toEqual({ activity: 'browsing' })
    expect(placeOf('fanmade', '/playlists/7')).toEqual({ activity: 'browsing' })
    // Never the address: a page of the player's own (their messages) is like any other.
    expect(placeOf('', '/chats/abc')).toEqual({ activity: 'browsing' })
  })
})

describe('a tab’s session name', () => {
  it('is one the server takes', () => {
    expect(sessionName()).toMatch(/^[A-Za-z0-9_-]{8,64}$/)
    expect(sessionName((bytes) => bytes.fill(7))).toBe('07'.repeat(16))
    expect(sessionName()).not.toBe(sessionName())
  })
})

/** A server that keeps what it was told, and answers as the test says. */
function wire() {
  const reports: Place[] = []
  const state = {
    visible: true,
    left: 0,
    answer: (): Promise<Reported> => Promise.resolve({ interval: 30 }),
  }
  const reporter = new Reporter({
    report: (place) => {
      reports.push(place)
      return state.answer()
    },
    leave: () => void state.left++,
    visible: () => state.visible,
  })
  return { reporter, reports, state }
}
const browsing: Place = { activity: 'browsing' }
const viewing: Place = { activity: 'viewing_chart', source: 'fanmade', chartId: chart }
const pass = (ms: number) => vi.advanceTimersByTimeAsync(ms)

describe('when a tab reports', () => {
  beforeEach(() => void vi.useFakeTimers())
  afterEach(() => void vi.useRealTimers())

  it('says nothing while nobody is signed in', async () => {
    const { reporter, reports } = wire()
    reporter.set(null, browsing)
    await pass(120_000)
    expect(reports).toEqual([])
  })

  it('reports at once when somebody signs in, then as often as the server asks', async () => {
    const { reporter, reports, state } = wire()
    state.answer = () => Promise.resolve({ interval: 45 })
    reporter.set('a', browsing)
    await pass(0)
    expect(reports).toEqual([browsing])
    await pass(44_000)
    expect(reports).toHaveLength(1)
    await pass(1000)
    expect(reports).toHaveLength(2)
  })

  it('keeps its own interval when the answer names none', async () => {
    const { reporter, reports, state } = wire()
    state.answer = () => Promise.resolve({})
    reporter.set('a', browsing)
    await pass(0)
    await pass(defaultInterval * 1000)
    expect(reports).toHaveLength(2)
  })

  it('reports a change of place sooner, but never within the least gap', async () => {
    const { reporter, reports } = wire()
    reporter.set('a', browsing)
    await pass(0)
    await pass(1000)
    reporter.set('a', viewing)
    await pass(leastGap - 1001)
    expect(reports).toEqual([browsing])
    await pass(1)
    expect(reports).toEqual([browsing, viewing])
    // Then in step with that report, not with the one before.
    await pass(29_999)
    expect(reports).toHaveLength(2)
    await pass(1)
    expect(reports).toHaveLength(3)
  })

  it('reports only the last of several places passed through', async () => {
    const { reporter, reports } = wire()
    reporter.set('a', browsing)
    await pass(0)
    reporter.set('a', viewing)
    reporter.set('a', { activity: 'editing' })
    await pass(leastGap)
    expect(reports).toEqual([browsing, { activity: 'editing' }])
  })

  it('does not report the same place again for a new address', async () => {
    const { reporter, reports } = wire()
    reporter.set('a', browsing)
    await pass(0)
    reporter.set('a', { ...browsing })
    await pass(leastGap)
    expect(reports).toHaveLength(1)
  })

  it('is silent while the page is hidden, and reports when it is shown again', async () => {
    const { reporter, reports, state } = wire()
    reporter.set('a', browsing)
    await pass(0)
    state.visible = false
    reporter.shown()
    await pass(300_000)
    expect(reports).toHaveLength(1)
    expect(state.left).toBe(0)
    state.visible = true
    reporter.shown()
    await pass(0)
    expect(reports).toHaveLength(2)
  })

  it('says it left when the page goes away, once it has reported', async () => {
    const { reporter, reports, state } = wire()
    reporter.end()
    expect(state.left).toBe(0)
    reporter.set('a', browsing)
    await pass(0)
    reporter.end()
    reporter.end()
    expect(state.left).toBe(1)
    await pass(120_000)
    expect(reports).toHaveLength(1)
    // Taken back out of the browser's cache, it is a session again.
    reporter.shown()
    await pass(0)
    expect(reports).toHaveLength(2)
  })

  it('does not say a player who signed out left: the session is no longer theirs to end', async () => {
    const { reporter, reports, state } = wire()
    reporter.set('a', browsing)
    await pass(0)
    reporter.set(null, browsing)
    reporter.end()
    expect(state.left).toBe(0)
    await pass(120_000)
    expect(reports).toHaveLength(1)
  })

  it('never asks again a server that has no such route', async () => {
    const { reporter, reports, state } = wire()
    state.answer = () => Promise.reject(new ApiError('none', 0, 404))
    reporter.set('a', browsing)
    await pass(0)
    reporter.set('a', viewing)
    await pass(300_000)
    expect(reports).toHaveLength(1)
  })

  it('stops for a player the server does not know, until another signs in', async () => {
    const { reporter, reports, state } = wire()
    state.answer = () => Promise.reject(new ApiError('who', 0, 401))
    reporter.set('a', browsing)
    await pass(0)
    await pass(300_000)
    expect(reports).toHaveLength(1)
    state.answer = () => Promise.resolve({ interval: 30 })
    reporter.set('b', browsing)
    await pass(leastGap)
    expect(reports).toHaveLength(2)
  })

  it('waits as long as a server that had too many asks', async () => {
    const { reporter, reports, state } = wire()
    state.answer = () => Promise.reject(new ApiError('slow down', 60, 429))
    reporter.set('a', browsing)
    await pass(0)
    await pass(59_999)
    expect(reports).toHaveLength(1)
    await pass(1)
    expect(reports).toHaveLength(2)
  })

  it('tries again in its turn after a failure of the line', async () => {
    const { reporter, reports, state } = wire()
    state.answer = () => Promise.reject(new TypeError('offline'))
    reporter.set('a', browsing)
    await pass(0)
    await pass(defaultInterval * 1000)
    expect(reports).toHaveLength(2)
  })

  it('follows a report still on its way with the place changed meanwhile', async () => {
    const { reporter, reports, state } = wire()
    let answer: (value: Reported) => void = () => {}
    state.answer = () => new Promise((resolve) => (answer = resolve))
    reporter.set('a', browsing)
    await pass(0)
    reporter.set('a', viewing)
    await pass(leastGap)
    expect(reports).toEqual([browsing])
    state.answer = () => Promise.resolve({ interval: 30 })
    answer({ interval: 30 })
    await pass(leastGap)
    expect(reports).toEqual([browsing, viewing])
  })
})

describe('the words for a presence', () => {
  const activities = [
    'menu',
    'song_select',
    'playing',
    'playingLocal',
    'result',
    'dan',
    'battle',
    'story',
    'multi_room',
    'remote_room',
    'world_lobby',
    'viewing_chart',
    'editing',
  ] as const
  const modes = ['double', 'practice', 'ghost', 'multi', 'remote'] as const
  it('are there in every language, for everything the server names', () => {
    for (const words of [zh, en, ja, ko]) {
      const p = words.presence
      for (const text of [p.inGame, p.onWebsite, p.lastSeen]) expect(text).toBeTruthy()
      for (const activity of activities) expect(p.activity[activity]).toBeTruthy()
      for (const mode of modes) expect(p.mode[mode]).toBeTruthy()
      expect(words.shell.footer.online_other).toContain('{{count}}')
    }
  })
})
