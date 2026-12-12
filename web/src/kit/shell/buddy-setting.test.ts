import { beforeEach, expect, it, vi } from 'vitest'
import { SPOT_KEY, buddyShown, resetBuddySpot, showBuddy } from './buddy-setting'

beforeEach(() => {
  const kept = new Map<string, string>()
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => kept.get(key) ?? null,
    setItem: (key: string, value: string) => void kept.set(key, value),
    removeItem: (key: string) => void kept.delete(key),
  })
})

it('shows the Don until the player hides it, and again when they ask', () => {
  expect(buddyShown()).toBe(true)
  showBuddy(false)
  expect(buddyShown()).toBe(false)
  showBuddy(true)
  expect(buddyShown()).toBe(true)
})

it('forgets where the Don was dragged to', () => {
  localStorage.setItem(SPOT_KEY, '{"right":10,"bottom":10}')
  resetBuddySpot()
  expect(localStorage.getItem(SPOT_KEY)).toBeNull()
})
