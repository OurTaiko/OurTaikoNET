import { askSource, type FileRoot } from './distribution'

// The chart player (the `otview` package) draws with three things it is given.
//
// Its skin and its virtual hands come with the package as files, which this site serves itself under
// assets/otview/<version>/ (vite.config.ts copies them into a build and names the folder).
//
// OTView resolves its own files relative to the visitor's distribution roots.
// Fonts come from the page.

/** Where the player fetches its skin and its virtual hands from; ends with a slash. */
export function playerAssets(): string {
  // A developer's own copy, from somewhere else (an OTView checkout's dev server has /assets/).
  const own = import.meta.env.VITE_OTVIEW_ASSETS as string | undefined
  if (own) return own.endsWith('/') ? own : own + '/'
  const path = import.meta.env.VITE_OTVIEW_ASSETS_PATH as string
  return new URL(import.meta.env.BASE_URL + path, location.href).href
}

/** This visitor's distribution root first, then the canonical one. */
export function distributionRootsOf(source: FileRoot): string[] {
  return [...new Set([source.baseUrl, source.canonicalBaseUrl])]
}

/** Where the player reads the stage from: a mirror that lacks a file is passed over. */
export async function playerDistributionRoots(): Promise<string[]> {
  return distributionRootsOf(await askSource())
}

/** The site's font, as the element is written in it, for the song's name and the numbers. */
export function playerFonts(element: Element): { title: string; numbers: string } {
  const family = getComputedStyle(element).fontFamily
  return { title: family, numbers: family }
}
