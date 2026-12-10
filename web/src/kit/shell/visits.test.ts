import { describe, expect, it } from 'vitest'
import { readerAt, type Listened } from './visits'

/** A window that keeps who listens, and tells them of what happens to it. */
function page() {
  const listeners = new Map<string, Set<EventListenerOrEventListenerObject>>()
  const listened: Listened = {
    addEventListener: (type, listener) => {
      if (listener) listeners.set(type, (listeners.get(type) ?? new Set()).add(listener))
    },
    removeEventListener: (type, listener) => {
      if (listener) listeners.get(type)?.delete(listener)
    },
  }
  const happen = (type: string, isTrusted: boolean) => {
    for (const listener of [...(listeners.get(type) ?? [])]) {
      if (typeof listener === 'function') listener({ type, isTrusted } as Event)
    }
  }
  const listening = () => [...listeners.values()].reduce((n, set) => n + set.size, 0)
  return { listened, happen, listening }
}

/** Whether `promise` has settled by the time what was already due has run. */
async function settled(promise: Promise<void>) {
  let done = false
  void promise.then(() => (done = true))
  await Promise.resolve()
  await Promise.resolve()
  return done
}

describe('somebody at the page', () => {
  it.each(['pointermove', 'pointerdown', 'keydown', 'wheel', 'touchstart'])(
    'is known by a %s',
    async (sign) => {
      const { listened, happen, listening } = page()
      const reader = readerAt(listened)
      expect(await settled(reader)).toBe(false)
      happen(sign, true)
      expect(await settled(reader)).toBe(true)
      expect(listening()).toBe(0)
    },
  )
  it('is not known by a page that scrolls or loads, as a program makes it', async () => {
    const { listened, happen } = page()
    const reader = readerAt(listened)
    for (const type of ['scroll', 'load', 'visibilitychange', 'focus']) happen(type, true)
    expect(await settled(reader)).toBe(false)
  })
  it('is not known by what a script makes up', async () => {
    const { listened, happen } = page()
    const reader = readerAt(listened)
    happen('pointermove', false)
    happen('keydown', false)
    expect(await settled(reader)).toBe(false)
    happen('keydown', true)
    expect(await settled(reader)).toBe(true)
  })
})
