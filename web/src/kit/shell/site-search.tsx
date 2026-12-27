// The top bar's search box: it searches the whole site (the /search page) and, as the text is
// typed, offers what it is the very name of (a chart's number or ID, a 段位 course's code), the
// site's own pages, the songs of both sources, and the 段位 courses, titles and events that match;
// while it is empty, what was searched before. Enter goes straight to the one thing the text names,
// else the page.
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightIcon,
  CalendarDotsIcon,
  ClockCounterClockwiseIcon,
  MagnifyingGlassIcon,
  MedalIcon,
  TagIcon,
  XIcon,
} from '@phosphor-icons/react'
import { chartText } from '../chart-language'
import type { ChartBase } from '../api/types'
import { danTitle } from '../dan-title'
import { eventPage } from '../events'
import { Button } from '../components/ui/button'
import { SourceTag } from '../components/source-tag'
import { cn } from '../lib/utils'
import { visit } from '../navigation'
import { clearSearchHistory, readSearchHistory, rememberSearch } from '../search-history'
import { danAddress, titleAddress } from '../search/catalogs'
import { findPages, pageNamed, type SitePage } from '../search/pages'
import { relaxedQueries } from '../search/text'
import { isSongName, searchSources, useSiteSearch, type DirectHit } from '../search/use-site-search'
import type { SourceId } from '../source'
import { titleName } from '../title-name'

const perSource = 4
// How many courses, titles and events are offered under the songs.
const perKind = 3
// And of the site's pages, over them.
const perPages = 5
const pause = 250

/** Where a thing a search names is. */
export const directAddress = (hit: DirectHit) =>
  hit.kind === 'chart' ? `/${hit.source}/charts/${hit.chart.id}` : danAddress(hit.dan.id)

/** Where the whole site is searched for a text. */
export const searchAddress = (text: string) =>
  text.trim() ? `/search?${new URLSearchParams({ q: text.trim() })}` : '/search'

const optionClassName =
  'flex w-full min-w-0 items-center gap-2.5 rounded-[12px] px-3 py-2 text-left text-sm text-foreground outline-none hover:bg-muted focus-visible:bg-muted'

export function SiteSearch({
  expanded,
  pages,
  onClose,
}: {
  /** On a narrow screen the box takes the whole top bar while it is open. */
  expanded: boolean
  /** The site's pages this visitor may open. */
  pages: SitePage[]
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
  const queryClient = useQueryClient()
  const typed = text.trim()
  const found = useSiteSearch(asked, { enabled: open, songs: perSource })
  // What is shown answers what is in the box now, not what was typed a moment ago.
  const current = asked === typed && !!asked
  const direct = current ? found.direct : []
  const songs = current
    ? searchSources.flatMap((source, index) =>
        (found.charts[index]?.items ?? [])
          // A chart named by its number is offered once, first.
          .filter(
            (chart) =>
              !direct.some(
                (hit) => hit.kind === 'chart' && hit.source === source && hit.chart.id === chart.id,
              ),
          )
          .map((chart) => ({ source, chart })),
      )
    : []
  const dans = current
    ? found.dans
        .filter((dan) => !direct.some((hit) => hit.kind === 'dan' && hit.dan.id === dan.id))
        .slice(0, perKind)
    : []
  const titles = current ? found.titles.slice(0, perKind) : []
  const events = current ? found.events.slice(0, perKind) : []
  // Known here, so offered at once.
  const foundPages = findPages(pages, typed).slice(0, perPages)
  const answered = current && found.settled
  const empty =
    answered &&
    !foundPages.length &&
    !direct.length &&
    !songs.length &&
    !dans.length &&
    !titles.length &&
    !events.length
  // Nothing for the whole text: its parts, each a search of its own.
  const parts = empty ? relaxedQueries(asked) : []

  const close = () => {
    setOpen(false)
    onClose()
  }
  const go = (query: string, address = searchAddress(query)) => {
    if (query.trim()) rememberSearch(query)
    setText('')
    setAsked('')
    close()
    visit(address)
  }
  // Enter on a page's own name opens it, unless a song is called the same: then every result, for
  // the visitor to choose. The songs may have to be asked for first; by then the box may hold
  // something else, or be gone.
  const enterPage = async (page: SitePage) => {
    const song = await isSongName(queryClient, typed, perSource)
    if (input.current?.value.trim() !== typed) return
    if (song) go(typed)
    else if (page.external) {
      window.open(page.href, '_blank', 'noopener,noreferrer')
      left()
    } else go(typed, page.href)
  }
  // Leaving by a suggestion's own link: the search is remembered, the box emptied.
  const left = () => {
    rememberSearch(typed)
    setText('')
    close()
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
        const page = pageNamed(pages, typed)
        if (page) return void enterPage(page)
        // The one thing the text names is where it leads; else every result.
        const only = answered && found.direct.length === 1
        go(text, only ? directAddress(found.direct[0]) : undefined)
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
              {direct.length > 0 && <Heading>{t('shell.goTo')}</Heading>}
              {direct.map((hit) =>
                hit.kind === 'chart' ? (
                  <ChartOption
                    key={`direct/${hit.source}/${hit.chart.id}`}
                    source={hit.source}
                    chart={hit.chart}
                    language={i18n.resolvedLanguage}
                    onClick={left}
                  />
                ) : (
                  <Option
                    key={`direct/${hit.dan.id}`}
                    href={directAddress(hit)}
                    icon={MedalIcon}
                    name={danTitle(hit.dan.title, i18n.resolvedLanguage)}
                    detail={t('shell.danCode', { code: hit.dan.code })}
                    onClick={left}
                  />
                ),
              )}
              {foundPages.length > 0 && <Heading>{t('shell.pages')}</Heading>}
              {foundPages.map(({ page, alias }) => (
                <Option
                  key={`page/${page.key}`}
                  href={page.href}
                  external={page.external}
                  icon={page.icon}
                  source={page.source}
                  name={page.label}
                  // An alias says why the page is here.
                  detail={alias ?? page.section}
                  onClick={left}
                />
              ))}
              {(direct.length > 0 || foundPages.length > 0) && songs.length > 0 && (
                <Heading>{t('shell.songs')}</Heading>
              )}
              {songs.map(({ source, chart }) => (
                <ChartOption
                  key={`${source}/${chart.id}`}
                  source={source}
                  chart={chart}
                  language={i18n.resolvedLanguage}
                  onClick={left}
                />
              ))}
              {dans.length > 0 && <Heading>{t('shell.dans')}</Heading>}
              {dans.map((dan) => (
                <Option
                  key={dan.id}
                  href={danAddress(dan.id)}
                  icon={MedalIcon}
                  name={danTitle(dan.title, i18n.resolvedLanguage)}
                  detail={dan.owner}
                  onClick={left}
                />
              ))}
              {titles.length > 0 && <Heading>{t('shell.titles')}</Heading>}
              {titles.map((title) => (
                <Option
                  key={title.id}
                  href={titleAddress(title)}
                  icon={TagIcon}
                  name={titleName(title, i18n.resolvedLanguage ?? '')}
                  detail={title.obtain || title.description}
                  onClick={left}
                />
              ))}
              {events.length > 0 && <Heading>{t('shell.events')}</Heading>}
              {events.map(({ source, event }) => (
                <Option
                  key={`${source}/${event.id}`}
                  href={eventPage(event.id)}
                  icon={CalendarDotsIcon}
                  source={source}
                  name={event.name}
                  onClick={left}
                />
              ))}
              {empty && (
                <p className="px-3 py-2 text-muted-foreground text-sm">
                  {t('shell.noSuggestions')}
                </p>
              )}
              {parts.length > 0 && <Heading>{t('shell.tryInstead')}</Heading>}
              {parts.map((part) => (
                <button
                  key={part}
                  type="button"
                  data-option
                  className={optionClassName}
                  onClick={() => {
                    setText(part)
                    setAsked(part)
                    input.current?.focus()
                  }}
                >
                  <MagnifyingGlassIcon
                    aria-hidden="true"
                    className="size-4 text-muted-foreground shrink-0"
                  />
                  <span className="truncate">{part}</span>
                </button>
              ))}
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

function Heading({ children }: { children: string }) {
  return <div className="px-3 pt-2 pb-1 font-bold text-muted-foreground text-xs">{children}</div>
}

function Option({
  href,
  external,
  icon: Mark,
  source,
  name,
  detail,
  onClick,
}: {
  href: string
  external?: boolean
  icon: SitePage['icon']
  source?: SourceId
  name: string
  detail?: string
  onClick: () => void
}) {
  return (
    <a
      href={href}
      {...(external && { target: '_blank', rel: 'noopener noreferrer' })}
      data-option
      className={optionClassName}
      onClick={onClick}
    >
      {source ? (
        <SourceTag source={source} />
      ) : (
        <Mark aria-hidden="true" className="size-4 text-muted-foreground shrink-0" />
      )}
      <span className="min-w-0">
        <span className="flex items-center gap-1.5 font-semibold">
          {source && (
            <Mark aria-hidden="true" className="size-3.5 text-muted-foreground shrink-0" />
          )}
          <span className="truncate">{name}</span>
        </span>
        {detail && <span className="block text-muted-foreground text-xs truncate">{detail}</span>}
      </span>
    </a>
  )
}

function ChartOption({
  source,
  chart,
  language,
  onClick,
}: {
  source: SourceId
  chart: ChartBase
  language?: string
  onClick: () => void
}) {
  const names = chartText(chart, language)
  return (
    <a
      href={`/${source}/charts/${chart.id}`}
      data-option
      className={optionClassName}
      onClick={onClick}
    >
      <SourceTag source={source} />
      <span className="min-w-0">
        <span className="block font-semibold truncate">{names.title}</span>
        {names.subtitle && (
          <span className="block text-muted-foreground text-xs truncate">{names.subtitle}</span>
        )}
      </span>
    </a>
  )
}
