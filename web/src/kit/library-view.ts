// How the chart list is laid out: a gallery of tiles to look around in, or a list of rows to
// compare by. The player's choice, kept in this browser.
import { useSyncExternalStore } from 'react'

export type LibraryView = 'grid' | 'list'
const storageKey = 'ourtaiko.library.view'
const watchers = new Set<() => void>()

export function libraryView(): LibraryView {
  try {
    return localStorage.getItem(storageKey) === 'list' ? 'list' : 'grid'
  } catch {
    return 'grid'
  }
}

export function chooseLibraryView(view: LibraryView) {
  try {
    localStorage.setItem(storageKey, view)
  } catch {
    // The choice then lasts only until the page is left.
  }
  watchers.forEach((watcher) => watcher())
}

function watch(watcher: () => void) {
  watchers.add(watcher)
  return () => void watchers.delete(watcher)
}
// A page drawn without a browser (tests, a first render) is the gallery.
export const useLibraryView = () => useSyncExternalStore(watch, libraryView, () => 'grid' as const)
