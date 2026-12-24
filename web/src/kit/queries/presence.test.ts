import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { gathering, maxAsked, presenceAddresses, type Presence } from './presence'

describe('asking of players’ presence', () => {
  beforeEach(() => void vi.useFakeTimers())
  afterEach(() => void vi.useRealTimers())

  it('asks of the players of one moment together, each once', async () => {
    const asked: string[][] = []
    const of = gathering((ids) => {
      asked.push(ids)
      return Promise.resolve(ids.map((userId) => ({ userId, online: userId === 'a' })))
    })
    const answers = Promise.all([of('a'), of('b'), of('a')])
    await vi.advanceTimersByTimeAsync(10)
    expect(asked).toEqual([['a', 'b']])
    expect(await answers).toEqual([
      { userId: 'a', online: true },
      { userId: 'b', online: false },
      { userId: 'a', online: true },
    ])
    // Those asked about later are another question.
    const later = of('c')
    await vi.advanceTimersByTimeAsync(10)
    expect(asked).toEqual([['a', 'b'], ['c']])
    expect(await later).toEqual({ userId: 'c', online: false })
  })

  it('asks of no more at once than the server answers', async () => {
    const asked: string[][] = []
    const of = gathering((ids) => {
      asked.push(ids)
      return Promise.resolve<Presence[]>([])
    })
    const ids = Array.from({ length: maxAsked + 5 }, (_, i) => `p${i}`)
    const answers = Promise.all(ids.map(of))
    await vi.advanceTimersByTimeAsync(10)
    expect(asked.map((some) => some.length)).toEqual([maxAsked, 5])
    // A player the answer leaves out is away.
    expect((await answers).every((presence) => !presence.online)).toBe(true)
  })

  it('tells every asker of a failure', async () => {
    const of = gathering(() => Promise.reject(new Error('down')))
    const answers = Promise.allSettled([of('a'), of('b')])
    await vi.advanceTimersByTimeAsync(10)
    expect((await answers).map((answer) => answer.status)).toEqual(['rejected', 'rejected'])
  })

  it('names the players in the address', () => {
    expect(presenceAddresses.of(['a', 'b c'])).toBe('/api/v2/presence?ids=a,b%20c')
  })
})
