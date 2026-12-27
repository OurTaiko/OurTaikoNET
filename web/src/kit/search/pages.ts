// The site's own pages, as the search under the top bar's box finds them: by the name the menu gives
// them in the visitor's language, or by another word for what is done there. Which pages there are is
// the menu's to say (../shell/menu).
import type { ComponentType } from 'react'
import type { SourceId } from '../source'
import { isNamed, textMatches } from './text'

export type SitePage = {
  key: string
  href: string
  label: string
  icon: ComponentType<{ className?: string; 'aria-hidden'?: boolean | 'true' | 'false' }>
  external?: boolean
  /** The group of the menu it is in. */
  section?: string
  /** The source whose page it is, for a page both sources have. */
  source?: SourceId
  /** Other words it is looked for by. */
  aliases: string[]
}

/** A page found, with the alias it was found by when not by its name. */
export type FoundPage = { page: SitePage; alias?: string }

/** The pages a search finds: the one of that very name first, then those by name, then by alias. */
export function findPages(pages: readonly SitePage[], query: string): FoundPage[] {
  if (!query.trim()) return []
  const named = pageNamed(pages, query)
  const byName: FoundPage[] = named ? [{ page: named }] : []
  const byAlias: FoundPage[] = []
  for (const page of pages) {
    if (page === named) continue
    if (textMatches([page.label], query)) {
      byName.push({ page })
      continue
    }
    const alias = page.aliases.find((word) => textMatches([word], query))
    if (alias) byAlias.push({ page, alias })
  }
  return [...byName, ...byAlias]
}

/** The page a search is the very name of; an alias is no name. */
export const pageNamed = (pages: readonly SitePage[], query: string) =>
  pages.find((page) => isNamed([page.label], query))
