import { askSource, type FileRoot } from './distribution'

// The chart player (the `otview` package) draws with three things it is given.
//
// Its skin comes with the package as files, which this site serves itself under
// assets/otview/<version>/ (vite.config.ts copies them into a build and names the folder).
//
// The stage behind the lane is the game's, already published for it and for pages like this one
// under the distribution root (the game's Tools/stage-publish): an index.json and the .otanim
// files it names.
//
// Its fonts are the page's: what is written over the lane is written in the site's own font.
export const stageFilesPath = 'stage/otanim/'

/** Where the player fetches its skin from; ends with a slash. */
export function playerAssets(): string {
  // A developer's own copy, from somewhere else (an OTView checkout's dev server has /assets/).
  const own = import.meta.env.VITE_OTVIEW_ASSETS as string | undefined
  if (own) return own.endsWith('/') ? own : own + '/'
  const path = import.meta.env.VITE_OTVIEW_ASSETS_PATH as string
  return new URL(import.meta.env.BASE_URL + path, location.href).href
}

/** The stage's folders, this visitor's root first and the canonical one behind it. */
export function stageRootsOf(source: FileRoot): string[] {
  return [...new Set([source.baseUrl, source.canonicalBaseUrl])].map(
    (root) => root + stageFilesPath,
  )
}

/** Where the player reads the stage from: a mirror that lacks a file is passed over. */
export async function playerStageRoots(): Promise<string[]> {
  return stageRootsOf(await askSource())
}

/** The site's font, as the element is written in it, for the song's name and the numbers. */
export function playerFonts(element: Element): { title: string; numbers: string } {
  const family = getComputedStyle(element).fontFamily
  return { title: family, numbers: family }
}
