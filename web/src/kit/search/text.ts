// How every search of the site reads what is typed, and how it holds a text against it: the
// search of the whole site, its suggestions under the top bar's box, the 段位 dojo and the title
// catalog all go by this, so a name one of them finds the others find too.

// Kanji whose Chinese simplified form differs from the Japanese one in names the site writes in
// Japanese (段位 ranks: 六級, 達人): 六级 and 达人 find them.
const variants: Record<string, string> = { 級: '级', 達: '达' }
const variantPattern = new RegExp(`[${Object.keys(variants).join('')}]`, 'g')

/**
 * A text as searches compare it: full-width letters and digits as their ordinary forms (NFKC),
 * lower case, katakana as hiragana, the few kanji above in their simplified form, and white space
 * as single spaces.
 */
export function normalizeSearch(text: string): string {
  return (
    text
      .normalize('NFKC')
      .toLowerCase()
      // ァ..ヶ to ぁ..ゖ: ユウゲン finds ゆうげん.
      .replace(/[ァ-ヶ]/g, (kana) => String.fromCharCode(kana.charCodeAt(0) - 0x60))
      .replace(variantPattern, (kanji) => variants[kanji])
      .replace(/\s+/g, ' ')
      .trim()
  )
}

/** The words of a search, each once. */
export function searchTerms(query: string): string[] {
  const text = normalizeSearch(query)
  return text ? [...new Set(text.split(' '))] : []
}

/**
 * Whether a thing named by `fields` answers `query`: every word of it is in one of the fields, or
 * the whole of it, spaces left out, is in one of them with its spaces left out (2026 六段 finds
 * 2026六段, and 2026六段 finds 2026 六段). An empty search matches everything.
 */
export function textMatches(
  fields: readonly (string | null | undefined)[],
  query: string,
): boolean {
  const terms = searchTerms(query)
  if (!terms.length) return true
  const texts = fields.filter((field): field is string => !!field).map(normalizeSearch)
  if (terms.every((term) => texts.some((text) => text.includes(term)))) return true
  const whole = terms.join('')
  return texts.some((text) => text.replaceAll(' ', '').includes(whole))
}

/** Whether `query` is the whole of one of the names, spaces left out: not merely in it. */
export function isNamed(names: readonly (string | null | undefined)[], query: string): boolean {
  const whole = normalizeSearch(query).replaceAll(' ', '')
  return !!whole && names.some((name) => normalizeSearch(name ?? '').replaceAll(' ', '') === whole)
}

// The kinds of character a search is cut between when it finds nothing as it was typed.
const runs = /[0-9]+|[a-z]+|[ぁ-ゟ゠-ヿ]+|[㐀-鿿豈-﫿]+/giu

/**
 * Shorter searches to try when one finds nothing: its words, and the runs of digits, Latin
 * letters, kana and kanji they are made of (2026六段: 2026 and 六段), the longest first, as they
 * were typed (the server's search of songs reads them so). A run of one character finds too much
 * to help and is left out, as is the search itself.
 */
export function relaxedQueries(query: string, most = 3): string[] {
  const typed = query.normalize('NFKC').replace(/\s+/g, ' ').trim()
  const seen = new Set([normalizeSearch(typed)])
  const found: string[] = []
  const offer = (part: string) => {
    const key = normalizeSearch(part)
    if ([...part].length < 2 || seen.has(key)) return
    seen.add(key)
    found.push(part)
  }
  for (const word of typed.split(' ')) {
    offer(word)
    for (const [run] of word.matchAll(runs)) offer(run)
  }
  return found.sort((a, b) => [...b].length - [...a].length).slice(0, most)
}

/** What a search could be the very name of: a 段位 course's code, a chart's number or ID. */
export type DirectQuery = { danCode?: string; chart?: string }

/**
 * A 段位 code is six letters or digits (typed in any case); a chart is found by its number (a
 * leading # allowed) or its 32-digit ID, as its own address takes them. A search can be both a code
 * and a number (123456); whatever exists is offered.
 */
export function directQuery(query: string): DirectQuery {
  const text = query.trim().normalize('NFKC')
  const direct: DirectQuery = {}
  if (/^[0-9a-z]{6}$/i.test(text)) direct.danCode = text.toUpperCase()
  const number = /^#?([1-9][0-9]{0,17})$/.exec(text)
  if (number) direct.chart = number[1]
  else if (/^[0-9a-f]{32}$/.test(text)) direct.chart = text
  return direct
}
