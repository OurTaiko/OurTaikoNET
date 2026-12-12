// What the visitor searched the whole site for, newest first, kept in this browser only.
const KEY = 'ourtaiko.search.history'
const most = 8

export function readSearchHistory(): string[] {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(KEY) ?? '[]')
    return Array.isArray(kept)
      ? kept.filter((item): item is string => typeof item === 'string' && !!item).slice(0, most)
      : []
  } catch {
    // Private windows and blocked storage: nothing is remembered.
    return []
  }
}

/** Puts a search first, once however it was capitalised, and gives the list as it now is. */
export function rememberSearch(query: string): string[] {
  const text = query.trim()
  if (!text) return readSearchHistory()
  const next = [
    text,
    ...readSearchHistory().filter((item) => item.toLowerCase() !== text.toLowerCase()),
  ].slice(0, most)
  try {
    localStorage.setItem(KEY, JSON.stringify(next))
  } catch {
    // As above.
  }
  return next
}

export function clearSearchHistory() {
  try {
    localStorage.removeItem(KEY)
  } catch {
    // As above.
  }
}
