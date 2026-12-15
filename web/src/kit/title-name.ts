// The title text in the page's language, else its own name.
export function titleName(
  title: { name: string; nameTranslations: Record<string, string> },
  language: string,
) {
  return title.nameTranslations?.[language] || title.name
}
