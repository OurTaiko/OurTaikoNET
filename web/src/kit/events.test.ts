import { describe, expect, it } from 'vitest'
import type { SiteEvent } from './api/types'
import { readChartFilters } from './components/chart-search'
import { entryBlock, eventPhase } from './events'

const event = (over: Partial<SiteEvent> = {}): SiteEvent => ({
  id: 'ni-xie-wo-ping-3',
  kind: 'charting',
  name: '你写我评第三期',
  description: '',
  startsAt: null,
  endsAt: null,
  open: true,
  requirements: [{ kind: 'bilibili_account', met: true }],
  eligible: true,
  singleEntry: false,
  entered: false,
  entryCount: 0,
  ...over,
})

describe('entryBlock', () => {
  it('lets a chart of no event be published', () => {
    expect(entryBlock(undefined)).toBe('')
  })
  it('lets a player who meets an open event enter it', () => {
    expect(entryBlock(event())).toBe('')
  })
  it('holds back a player who does not meet what the event asks', () => {
    const unmet = event({
      eligible: false,
      requirements: [{ kind: 'bilibili_account', met: false }],
    })
    expect(entryBlock(unmet)).toBe('requirements')
  })
  it('holds back a second chart from an event that takes one of each uploader', () => {
    expect(entryBlock(event({ singleEntry: true }))).toBe('')
    expect(entryBlock(event({ singleEntry: true, entered: true }))).toBe('entered')
    expect(entryBlock(event({ entered: true }))).toBe('')
    expect(entryBlock(event({ singleEntry: true, entered: true, open: false }))).toBe('closed')
  })
  it('says an event is closed before it says what the player lacks', () => {
    expect(entryBlock(event({ open: false }))).toBe('closed')
    expect(entryBlock(event({ open: false, eligible: false }))).toBe('closed')
  })
})

describe('eventPhase', () => {
  const now = Date.parse('2026-12-02T00:00:00Z')
  it('is open while the server says the event takes charts', () => {
    expect(eventPhase(event(), now)).toBe('open')
  })
  it('tells one that has not begun from one that is over', () => {
    const upcoming = event({ open: false, startsAt: '2026-12-03T16:00:00Z' })
    expect(eventPhase(upcoming, now)).toBe('upcoming')
    const ended = event({
      open: false,
      startsAt: '2026-11-01T00:00:00Z',
      endsAt: '2026-12-01T00:00:00Z',
    })
    expect(eventPhase(ended, now)).toBe('ended')
    expect(eventPhase(event({ open: false, endsAt: '2026-12-01T00:00:00Z' }), now)).toBe('ended')
  })
})

describe('readChartFilters', () => {
  it('reads the event the list is of', () => {
    const filters = readChartFilters(new URLSearchParams('event=ni-xie-wo-ping-3'), [])
    expect(filters.event).toBe('ni-xie-wo-ping-3')
    expect(readChartFilters(new URLSearchParams(''), []).event).toBe('')
  })
})
