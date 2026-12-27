/** A text given in several languages, in the page's: else in Japanese, else in any; '' for none. */
export function localText(texts: Record<string, string>, language?: string) {
  const key = language?.startsWith('zh') ? 'zh' : (language ?? '').split('-')[0]
  return texts[key] || texts.ja || Object.values(texts).find(Boolean) || ''
}

/** The name of a course or a pack of them. */
export const danTitle = (title: Record<string, string>, language?: string) =>
  localText(title, language) || '—'
