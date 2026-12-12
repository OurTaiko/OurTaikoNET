// Whether the floating Don is on show, and a way to put it back in its corner. Both are the
// player's choice, kept in this browser like the theme.
import { useSyncExternalStore } from 'react'

const shownKey = 'ourtaiko.buddy.shown'
/** Where the player dragged the Don to (don-buddy reads and writes it). */
export const SPOT_KEY = 'ourtaiko.buddy.spot'

const watchers = new Set<() => void>()
// Counts the times the Don was sent back to its corner: one drawn before is drawn anew.
let resets = 0
const tell = () => watchers.forEach((watcher) => watcher())

export function buddyShown(): boolean {
  try {
    return localStorage.getItem(shownKey) !== 'hidden'
  } catch {
    return true
  }
}

export function showBuddy(shown: boolean) {
  try {
    if (shown) localStorage.removeItem(shownKey)
    else localStorage.setItem(shownKey, 'hidden')
  } catch {
    // The choice then lasts only until the page is left.
  }
  tell()
}

/** Forgets where the Don was dragged to: it stands in its corner again. */
export function resetBuddySpot() {
  try {
    localStorage.removeItem(SPOT_KEY)
  } catch {
    // Nothing was kept.
  }
  resets++
  tell()
}

function watch(watcher: () => void) {
  watchers.add(watcher)
  // Another tab changed it.
  const other = (event: StorageEvent) => event.key === shownKey && tell()
  window.addEventListener('storage', other)
  return () => {
    watchers.delete(watcher)
    window.removeEventListener('storage', other)
  }
}
export const useBuddyShown = () => useSyncExternalStore(watch, buddyShown)
export const useBuddyResets = () => useSyncExternalStore(watch, () => resets)
