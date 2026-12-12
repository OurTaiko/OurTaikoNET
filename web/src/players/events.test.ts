import { describe, expect, it } from 'vitest'
import { entriesCsv, fromLocalInput, orderEvents, toLocalInput, type SourceEvent } from './events'

const event = (id: string, over: Partial<SourceEvent> = {}): SourceEvent => ({
  id,
  source: 'fanmade',
  kind: 'charting',
  name: id,
  description: '',
  startsAt: null,
  endsAt: null,
  open: false,
  requirements: [],
  eligible: false,
  singleEntry: false,
  entered: false,
  entryCount: 0,
  ...over,
})

describe('orderEvents', () => {
  it('puts those taking charts first, then those to come, then those over', () => {
    const now = Date.parse('2026-12-02T00:00:00Z')
    const ordered = orderEvents(
      [
        event('over', { startsAt: '2026-10-01T00:00:00Z', endsAt: '2026-11-01T00:00:00Z' }),
        event('to-come', { startsAt: '2026-12-03T16:00:00Z', endsAt: '2026-12-31T16:00:00Z' }),
        event('open', { open: true, startsAt: '2026-11-20T00:00:00Z' }),
        event('older', { startsAt: '2026-08-01T00:00:00Z', endsAt: '2026-09-01T00:00:00Z' }),
      ],
      now,
    )
    expect(ordered.map((item) => item.id)).toEqual(['open', 'to-come', 'over', 'older'])
  })
})

describe('the times of an event in a form', () => {
  it('come back as they were typed', () => {
    const typed = '2026-12-04T00:00'
    const kept = fromLocalInput(typed)
    expect(kept).toBe(new Date(2026, 11, 4, 0, 0).toISOString())
    expect(toLocalInput(kept)).toBe(typed)
  })
  it('are none when left empty or not a time', () => {
    expect(fromLocalInput('')).toBeNull()
    expect(fromLocalInput('soon')).toBeNull()
    expect(toLocalInput(null)).toBe('')
  })
})

describe('entriesCsv', () => {
  it('keeps a name from being read as a formula', () => {
    const row = { chart: '=1+1', chartId: 'c', player: '@me', playerId: 'u', uid: '1', at: '' }
    expect(entriesCsv([row]).split('\r\n')[1]).toBe(`"'=1+1","c","'@me","u","1",""`)
  })
  it('quotes every cell, a quote in one doubled', () => {
    const text = entriesCsv([
      {
        chart: 'A "quoted", title',
        chartId: 'c1',
        player: '玩家',
        playerId: 'u1',
        uid: '4279',
        at: '2026-12-04T01:00:00Z',
      },
    ])
    expect(text).toBe(
      '"chart","chart_id","player","player_id","bilibili_uid","entered_at"\r\n' +
        '"A ""quoted"", title","c1","玩家","u1","4279","2026-12-04T01:00:00Z"\r\n',
    )
  })
})
