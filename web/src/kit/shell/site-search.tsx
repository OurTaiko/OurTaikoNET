// The top bar's search box: it searches the whole site (the /search page), offers the songs of
// both sources that match what is typed so far, and what was searched before while it is empty.
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueries } from '@tanstack/react-query'
import {
  ArrowRightIcon,
  ClockCounterClockwiseIcon,
  MagnifyingGlassIcon,
  XIcon,
} from '@phosphor-icons/react'
import { chartText } from '../chart-language'
import { Button } from '../components/ui/button'
import { SourceTag } from '../components/source-tag'
import { cn } from '../lib/utils'
import { visit } from '../navigation'
import { chartQueries } from '../queries/charts'
import { clearSearchHistory, readSearchHistory, rememberSearch } from '../search-history'
import type { SourceId } from '../source'

// The official songs first, as on the search page.
const sources: SourceId[] = ['official', 'fanmade']
const perSource = 4
const pause = 250

/** Where the whole site is searched for a text. */
export const searchAddress = (text: string) =>
  text.trim() ? `/search?${new URLSearchParams({ q: text.trim() })}` : '/search'

const optionClassName =
  'flex w-full min-w-0 items-center gap-2.5 rounded-[12px] px-3 py-2 text-left text-sm text-foreground outline-none hover:bg-muted focus-visible:bg-muted'

export function SiteSearch({
  expanded,
  onClose,
}: {
  /** On a narrow screen the box takes the whole top bar while it is open. */
  expanded: boolean
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const [text, setText] = useState('')
  const [asked, setAsked] = useState('')
  const [open, setOpen] = useState(false)
  const [history, setHistory] = useState<string[]>([])
  const box = useRef<HTMLFormElement>(null)
  const input = useRef<HTMLInputElement>(null)
  // Asked once the typing pauses, not for every letter.
  useEffect(() => {
    const timer = setTimeout(() => setAsked(text.trim()), pause)
    return () => clearTimeout(timer)
  }, [text])
  const typed = text.trim()
  const lists = useQueries({
    queries: sources.map((source) => ({
      ...chartQueries.list(
        { q: asked, page: 1, pageSize: perSource, order: 'relevance' },
        false,
        source,
      ),
      enabled: open && !!asked,
      placeholderData: undefined,
      refetchOnMount: false,
      retry: false,
    })),
  })
  // What is shown answers what is in the box now, not what was typed a moment ago.
  const current = asked === typed
  const songs = current
    ? sources.flatMap((source, index) =>
        (lists[index].data?.items ?? []).map((chart) => ({ source, chart })),
      )
    : []
  const answered = current && !!asked && lists.every((list) => !list.isPending)

  const close = () => {
    setOpen(false)
    onClose()
  }
  const go = (query: string) => {
    if (query.trim()) rememberSearch(query)
    setText('')
    setAsked('')
    close()
    visit(searchAddress(query))
  }
  // The arrows walk the box and its options; Escape gives the page back.
  const onKeyDown = (event: KeyboardEvent<HTMLFormElement>) => {
    if (event.key === 'Escape' && open) {
      event.preventDefault()
      setOpen(false)
      input.current?.focus()
      return
    }
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
    const stops = [
      input.current,
      ...(box.current?.querySelectorAll<HTMLElement>('[data-option]') ?? []),
    ].filter((stop): stop is HTMLElement => !!stop)
    const at = stops.indexOf(document.activeElement as HTMLElement)
    if (at < 0) return
    event.preventDefault()
    setOpen(true)
    stops[(at + (event.key === 'ArrowDown' ? 1 : stops.length - 1)) % stops.length].focus()
  }
  const showHistory = open && !typed && history.length > 0
  const showSongs = open && !!typed
  return (
    <form
      ref={box}
      action="/search"
      role="search"
      // Searched in place, like every link of the site; the action is for a page whose
      // scripts did not load.
      onSubmit={(event) => {
        event.preventDefault()
        go(text)
      }}
      onKeyDown={onKeyDown}
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false)
      }}
      className={cn(
        'glass relative items-center gap-2.5 px-5 rounded-full h-12 text-muted-foreground focus-within:ring-3 focus-within:ring-ring/30',
        expanded ? 'flex flex-1' : 'hidden lg:flex w-72 shrink',
      )}
    >
      <MagnifyingGlassIcon className="size-5 shrink-0" aria-hidden="true" />
      <input
        ref={input}
        type="search"
        name="q"
        autoComplete="off"
        aria-label={t('shell.searchAll')}
        placeholder={t('shell.searchAll')}
        autoFocus={expanded}
        value={text}
        onChange={(event) => {
          setText(event.target.value)
          setOpen(true)
        }}
        onFocus={() => {
          setHistory(readSearchHistory())
          setOpen(true)
        }}
        className="flex-1 bg-transparent outline-none min-w-0 text-foreground text-sm placeholder:text-muted-foreground"
      />
      {expanded && (
        <Button
          variant="ghost"
          size="icon-sm"
          className="-mr-3"
          type="button"
          aria-label={t('shell.closeSearch')}
          onClick={close}
        >
          <XIcon aria-hidden="true" />
        </Button>
      )}
      {(showHistory || showSongs) && (
        <div
          data-testid="search-suggestions"
          className="top-full right-0 left-0 z-50 absolute bg-popover shadow-elev-2 mt-2 p-1.5 border rounded-[20px] max-h-[70svh] overflow-y-auto text-popover-foreground"
        >
          {showHistory && (
            <>
              <div className="flex justify-between items-center gap-3 px-3 py-1.5 text-muted-foreground text-xs">
                <span className="font-bold">{t('shell.recentSearches')}</span>
                <button
                  type="button"
                  className="rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring text-link hover:underline"
                  onClick={() => {
                    clearSearchHistory()
                    setHistory([])
                    input.current?.focus()
                  }}
                >
                  {t('shell.clearSearches')}
                </button>
              </div>
              {history.map((item) => (
                <button
                  key={item}
                  type="button"
                  data-option
                  className={optionClassName}
                  onClick={() => go(item)}
                >
                  <ClockCounterClockwiseIcon
                    aria-hidden="true"
                    className="size-4 text-muted-foreground shrink-0"
                  />
                  <span className="truncate">{item}</span>
                </button>
              ))}
            </>
          )}
          {showSongs && (
            <>
              {songs.map(({ source, chart }) => {
                const names = chartText(chart, i18n.resolvedLanguage)
                return (
                  <a
                    key={`${source}/${chart.id}`}
                    href={`/${source}/charts/${chart.id}`}
                    data-option
                    className={optionClassName}
                    onClick={() => {
                      rememberSearch(typed)
                      setText('')
                      close()
                    }}
                  >
                    <SourceTag source={source} />
                    <span className="min-w-0">
                      <span className="block font-semibold truncate">{names.title}</span>
                      {names.subtitle && (
                        <span className="block text-muted-foreground text-xs truncate">
                          {names.subtitle}
                        </span>
                      )}
                    </span>
                  </a>
                )
              })}
              {answered && !songs.length && (
                <p className="px-3 py-2 text-muted-foreground text-sm">
                  {t('shell.noSuggestions')}
                </p>
              )}
              {/* Playlists and players are on the page of every result. */}
              <button type="submit" data-option className={cn(optionClassName, 'text-link')}>
                <ArrowRightIcon aria-hidden="true" className="size-4 shrink-0" />
                <span className="font-semibold truncate">
                  {t('shell.allResults', { q: typed })}
                </span>
              </button>
            </>
          )}
        </div>
      )}
    </form>
  )
}
