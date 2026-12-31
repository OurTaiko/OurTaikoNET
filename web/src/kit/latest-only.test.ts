import { describe, expect, it } from 'vitest'
import { latestOnly } from './latest-only'

/** A task that ends when told to. */
function held(log: string[], name: string) {
  let end = () => {}
  let fail: (error: Error) => void = () => {}
  const done = new Promise<void>((resolve, reject) => {
    end = resolve
    fail = reject
  })
  return { end: () => end(), fail: () => fail(new Error(name)), task: () => (log.push(name), done) }
}

describe('latestOnly', () => {
  it('sends the first at once and then only the newest', async () => {
    const saves = latestOnly()
    const log: string[] = []
    const [a, b, c] = ['a', 'b', 'c'].map((name) => held(log, name))
    const results = [saves.run(a.task), saves.run(b.task), saves.run(c.task)]
    // Asked for in the same moment, the newest is all that is wanted.
    c.end()
    expect(await Promise.all(results)).toEqual([false, false, true])
    expect(log).toEqual(['c'])
  })

  it('waits for the one that is running', async () => {
    const saves = latestOnly()
    const log: string[] = []
    const [a, b, c] = ['a', 'b', 'c'].map((name) => held(log, name))
    const first = saves.run(a.task)
    await Promise.resolve()
    const others = [saves.run(b.task), saves.run(c.task)]
    expect(log).toEqual(['a'])
    a.end()
    c.end()
    expect(await first).toBe(false)
    expect(await Promise.all(others)).toEqual([false, true])
    expect(log).toEqual(['a', 'c'])
  })

  it('reports a failure only when nothing newer makes up for it', async () => {
    const saves = latestOnly()
    const log: string[] = []
    const [a, b, c] = ['a', 'b', 'c'].map((name) => held(log, name))
    const first = saves.run(a.task)
    await Promise.resolve()
    const second = saves.run(b.task)
    a.fail()
    expect(await first).toBe(false)
    b.fail()
    await expect(second).rejects.toThrow('b')
    await saves.settled()
    const third = saves.run(c.task)
    c.end()
    expect(await third).toBe(true)
  })
})
