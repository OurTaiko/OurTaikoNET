import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from './ui/button'
import { Input } from './ui/input'

/** The page a typed number asks for, kept within the pages there are; null when it is no number. */
export function pageAsked(text: string, pages: number) {
  const asked = Number(text.trim())
  if (!text.trim() || !Number.isFinite(asked)) return null
  return Math.min(Math.max(1, pages), Math.max(1, Math.floor(asked)))
}

/**
 * The pages of a list, below it: the one before, the one after, and any by its number. Turning
 * the page goes back to the top of it, since these buttons are at its foot; arriving at a page
 * (Back, a link) scrolls nowhere, so the browser can put the reader where they were.
 */
export function Pager({
  label,
  page,
  pages,
  onPage,
}: {
  /** What the pages are of, for the navigation's name. */
  label: string
  page: number
  pages: number
  onPage: (page: number) => void
}) {
  const { t } = useTranslation()
  // What is being typed; null while the box shows the page on show.
  const [typed, setTyped] = useState<string | null>(null)
  if (pages <= 1) return null
  const turn = (to: number) => {
    setTyped(null)
    if (to === page) return
    onPage(to)
    window.scrollTo(0, 0)
  }
  return (
    <nav
      aria-label={label}
      className="flex flex-wrap items-center justify-center gap-4 py-4 text-sm"
    >
      <Button variant="outline" disabled={page <= 1} onClick={() => turn(page - 1)}>
        {t('messages.previous')}
      </Button>
      <form
        className="flex items-center gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          turn(pageAsked(typed ?? '', pages) ?? page)
        }}
      >
        <Input
          aria-label={t('messages.pageNumber', { pages })}
          inputMode="numeric"
          enterKeyHint="go"
          autoComplete="off"
          className="w-14 px-2 text-center tabular-nums"
          value={typed ?? String(page)}
          onFocus={(event) => event.currentTarget.select()}
          onChange={(event) => setTyped(event.currentTarget.value)}
          onBlur={() => turn(pageAsked(typed ?? '', pages) ?? page)}
        />
        <span aria-hidden="true" className="text-muted-foreground tabular-nums">
          / {pages}
        </span>
      </form>
      <Button variant="outline" disabled={page >= pages} onClick={() => turn(page + 1)}>
        {t('messages.next')}
      </Button>
    </nav>
  )
}
