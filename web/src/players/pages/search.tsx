import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useQueries, useQuery } from '@tanstack/react-query'
import type { Dan, Playlist, SiteEvent } from '@sitekit/api/types'
import {
  CalendarDotsIcon,
  CaretRightIcon,
  ClockCounterClockwiseIcon,
  MedalIcon,
  TagIcon,
} from '@phosphor-icons/react'
import { EmptyState } from '@sitekit/components/empty-state'
import { PageHero } from '@sitekit/components/page-hero'
import { PublicUserCard } from '@sitekit/components/public-user-card'
import { SearchInput } from '@sitekit/components/search-input'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { PageMeta } from '@sitekit/head'
import { cn } from '@sitekit/lib/utils'
import { directoryQuery } from '@sitekit/queries/directory'
import { clearSearchHistory, readSearchHistory, rememberSearch } from '@sitekit/search-history'
import { danAddress, titleAddress, type CatalogTitle } from '@sitekit/search/catalogs'
import { findPages, type FoundPage } from '@sitekit/search/pages'
import { relaxedQueries } from '@sitekit/search/text'
import { searchSources, useSiteSearch } from '@sitekit/search/use-site-search'
import { useSearchPages } from '@sitekit/shell/menu'
import type { SourceId } from '@sitekit/source'
import { danHex } from '@sitekit/dan-colors'
import { danNames } from '@sitekit/dan-names'
import { danTitle } from '@sitekit/dan-title'
import { EventPhase, eventPage } from '@sitekit/events'
import { titleName } from '@sitekit/title-name'
import { SongTile, SourceTag } from '@players/components/song-tile'
import { PlaylistCover, playlistPage } from '@players/featured'
import { playerQueries } from '@players/queries'

export const searchTabs = [
  'all',
  'official',
  'fanmade',
  'dans',
  'playlists',
  'titles',
  'events',
  'players',
] as const
type Tab = (typeof searchTabs)[number]

// A source's page of charts, and how many of it the tab of everything shows.
const chartsAsked = 24
const few = 6
// How many courses, playlists, titles, events and players the tab of everything shows.
const fewRows = 4
// The shorter searches offered when one finds nothing, and how much each shows.
const relatedRows = 3

function Section({
  title,
  count,
  more,
  children,
}: {
  title: ReactNode
  count?: number
  /** Where the rest is, and what the link says. */
  more?: { href: string; label: string }
  children: ReactNode
}) {
  return (
    <section className="space-y-3 min-w-0">
      <div className="flex flex-wrap justify-between items-baseline gap-x-4 gap-y-1">
        <h2 className="flex items-baseline gap-2 font-extrabold text-lg">
          {title}
          {count !== undefined && (
            <span className="font-semibold text-muted-foreground text-sm tabular-nums">
              {count}
            </span>
          )}
        </h2>
        {more && (
          <a
            href={more.href}
            className="inline-flex items-center gap-1 rounded-md outline-none focus-visible:ring-3 focus-visible:ring-ring font-semibold text-link text-sm hover:underline whitespace-nowrap shrink-0"
          >
            {more.label}
            <CaretRightIcon aria-hidden="true" className="size-4" />
          </a>
        )}
      </div>
      {children}
    </section>
  )
}

function PlaylistRow({ source, playlist }: { source: SourceId; playlist: Playlist }) {
  const { t } = useTranslation()
  const count = t('playlists.songCount', { count: playlist.chartCount })
  return (
    <a href={playlistPage(source, playlist.id)} data-accent={source} className={rowClass}>
      <PlaylistCover playlist={playlist} className="rounded-[14px] size-14 shrink-0" />
      <span className="min-w-0">
        <span className="block font-bold text-sm truncate">{playlist.name}</span>
        <span className="flex items-center gap-2 mt-1 text-muted-foreground text-xs">
          <SourceTag source={source} />
          <span className="truncate">
            {playlist.owner ? `${count} · ${playlist.owner.nickname}` : count}
          </span>
        </span>
      </span>
    </a>
  )
}

const rowClass =
  'flex items-center gap-3 bg-card shadow-elev-1 hover:shadow-elev-2 p-3 rounded-[20px] outline-none focus-visible:ring-3 focus-visible:ring-ring min-w-0 transition-shadow'
const rowsClass = 'gap-3 grid grid-cols-[repeat(auto-fill,minmax(min(18rem,100%),1fr))]'

/** A row's mark: the kind of thing it is, in the colour given or the page's own. */
function RowMark({ children, color }: { children: ReactNode; color?: string }) {
  return (
    <span
      aria-hidden="true"
      className="flex justify-center items-center bg-muted rounded-[14px] size-14 text-muted-foreground shrink-0"
      style={color ? { backgroundColor: color, color: 'white' } : undefined}
    >
      {children}
    </span>
  )
}

function DanRow({ dan }: { dan: Dan }) {
  const { t, i18n } = useTranslation()
  const rank = dan.rewards.dan === undefined ? undefined : danNames[dan.rewards.dan]
  return (
    <a href={danAddress(dan.id)} className={rowClass}>
      <RowMark color={danHex(dan.color)}>
        <MedalIcon className="size-7" weight="fill" />
      </RowMark>
      <span className="min-w-0">
        <span className="block font-bold text-sm truncate">
          {danTitle(dan.title, i18n.resolvedLanguage)}
        </span>
        <span className="block mt-1 text-muted-foreground text-xs truncate">
          {[
            rank,
            t('search.danSongs', { count: dan.songs.length }),
            t('search.danCode', { code: dan.code }),
            dan.owner,
          ]
            .filter(Boolean)
            .join(' · ')}
        </span>
      </span>
    </a>
  )
}

function TitleRow({ title }: { title: CatalogTitle }) {
  const { i18n } = useTranslation()
  return (
    <a href={titleAddress(title)} className={rowClass}>
      <RowMark>
        <TagIcon className="size-7" weight="fill" />
      </RowMark>
      <span className="min-w-0">
        <span className="block font-bold text-sm truncate">
          {titleName(title, i18n.resolvedLanguage ?? '')}
        </span>
        <span className="block mt-1 text-muted-foreground text-xs truncate">
          {title.obtain || title.description || title.ownerName}
        </span>
      </span>
    </a>
  )
}

function EventRow({ source, event }: { source: SourceId; event: SiteEvent }) {
  const { t } = useTranslation()
  return (
    <a href={eventPage(event.id)} data-accent={source} className={rowClass}>
      <RowMark>
        <CalendarDotsIcon className="size-7" weight="fill" />
      </RowMark>
      <span className="min-w-0">
        <span className="block font-bold text-sm truncate">{event.name}</span>
        <span className="flex items-center gap-2 mt-1 text-muted-foreground text-xs">
          <SourceTag source={source} />
          <EventPhase event={event} />
          <span className="truncate">{t('search.eventEntries', { count: event.entryCount })}</span>
        </span>
      </span>
    </a>
  )
}

function PageRow({ page, alias }: FoundPage) {
  return (
    <a
      href={page.href}
      {...(page.external && { target: '_blank', rel: 'noopener noreferrer' })}
      data-accent={page.source}
      className={rowClass}
    >
      <RowMark>
        <page.icon className="size-7" />
      </RowMark>
      <span className="min-w-0">
        <span className="block font-bold text-sm truncate">{page.label}</span>
        <span className="flex items-center gap-2 mt-1 text-muted-foreground text-xs">
          {page.source && <SourceTag source={page.source} />}
          {/* An alias says why the page is here. */}
          <span className="truncate">{alias ?? page.section}</span>
        </span>
      </span>
    </a>
  )
}

/** Where the search for `text` is. */
const searchAddress = (text: string) => `/search?${new URLSearchParams({ q: text })}`

/**
 * What a shorter search finds, offered when the whole one finds nothing: `2026六段` is no song,
 * but `六段` is a course and `2026` may be in a name.
 */
function Related({ query }: { query: string }) {
  const { t } = useTranslation()
  const found = useSiteSearch(query, { enabled: true, songs: relatedRows })
  const songs = searchSources.flatMap((source, index) =>
    (found.charts[index]?.items ?? []).map((chart) => ({ source, chart })),
  )
  const rows = [
    ...found.direct
      .filter((hit) => hit.kind === 'dan')
      .map(({ dan }) => <DanRow key={`direct/${dan.id}`} dan={dan} />),
    ...found.dans
      .filter((dan) => !found.direct.some((hit) => hit.kind === 'dan' && hit.dan.id === dan.id))
      .map((dan) => <DanRow key={dan.id} dan={dan} />),
    ...found.titles.map((title) => <TitleRow key={title.id} title={title} />),
    ...found.events.map(({ source, event }) => (
      <EventRow key={`${source}/${event.id}`} source={source} event={event} />
    )),
  ].slice(0, relatedRows)
  if (!found.settled || (!songs.length && !rows.length)) return null
  return (
    <Section
      title={t('search.relatedFor', { q: query })}
      more={{ href: searchAddress(query), label: t('search.searchFor', { q: query }) }}
    >
      <div className="space-y-3" data-testid="search-related">
        {songs.length > 0 && (
          <div className="song-grid">
            {songs.slice(0, relatedRows).map(({ source, chart }) => (
              <SongTile key={`${source}/${chart.id}`} source={source} chart={chart} />
            ))}
          </div>
        )}
        {rows.length > 0 && <div className={rowsClass}>{rows}</div>}
      </div>
    </Section>
  )
}

/**
 * The whole site searched for one text, each kind under a tab that counts what it found: the
 * site's own pages (under the tab of everything only), the songs of both sources (named exactly so first), the 段位 courses, public playlists, titles,
 * events and players. A chart's number or ID and a course's code lead to it first. When the text
 * finds nothing, its parts are searched instead. The top bar's search box comes here; a source's
 * own list and filters are a link away.
 */
export function SearchPage() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const q = (params.get('q') ?? '').trim()
  const tab: Tab = searchTabs.find((value) => value === params.get('tab')) ?? 'all'
  const [pending, setPending] = useState(false)
  const [history, setHistory] = useState(readSearchHistory)
  useEffect(() => {
    if (q) setHistory(rememberSearch(q))
  }, [q])
  const search = useCallback(
    (text: string) =>
      setParams(
        (current) => {
          const next = new URLSearchParams(current)
          if (text.trim()) next.set('q', text.trim())
          else next.delete('q')
          return next
        },
        { replace: true },
      ),
    [setParams],
  )
  const site = useSiteSearch(q, { enabled: !!q, songs: chartsAsked })
  const pages = findPages(useSearchPages(), q)
  const charts = site.charts
  const playlists = useQueries({
    queries: searchSources.map((source) => ({
      ...playerQueries.playlistsFound(source, q),
      enabled: !!q,
    })),
  })
  const players = useQuery({
    ...directoryQuery({ q, sort: 'active', page: 1, pageSize: 12 }),
    enabled: !!q,
    placeholderData: undefined,
    // The songs do not wait for a list of players that cannot be read.
    retry: false,
  })
  // The course a code names is shown once, among the hits, not again under the courses.
  const directDans = new Set(site.direct.flatMap((hit) => (hit.kind === 'dan' ? [hit.dan.id] : [])))
  const dans = site.dans.filter((dan) => !directDans.has(dan.id))
  const found: Record<Tab, number | undefined> = {
    official: charts[0]?.total,
    fanmade: charts[1]?.total,
    dans: site.settled ? site.dans.length : undefined,
    playlists: playlists.every((list) => list.data)
      ? playlists.reduce((sum, list) => sum + (list.data?.length ?? 0), 0)
      : undefined,
    titles: site.settled ? site.titles.length : undefined,
    events: site.settled ? site.events.length : undefined,
    players: players.data?.total,
    all: undefined,
  }
  const settled = site.settled && playlists.every((list) => !list.isPending) && !players.isPending
  // Nothing under the chosen tab; under the tab of everything, nothing of any kind.
  const nothing =
    settled &&
    !pending &&
    (tab === 'all'
      ? !site.direct.length &&
        !pages.length &&
        searchTabs.every((name) => name === 'all' || !found[name])
      : !found[tab])
  const failed = site.failed || playlists.some((list) => list.isError) || players.isError
  const labels: Record<Tab, string> = {
    all: t('search.all'),
    official: t('shell.official'),
    fanmade: t('shell.fanmade'),
    dans: t('search.dans'),
    playlists: t('shell.playlists'),
    titles: t('shell.titles'),
    events: t('shell.events'),
    players: t('shell.players'),
  }
  const shows = (name: Tab) => tab === 'all' || tab === name
  const some = <T,>(items: T[]) => (tab === 'all' ? items.slice(0, fewRows) : items)
  // Under the tab of everything only: what the text's parts find, when the whole finds nothing.
  const related = nothing && tab === 'all' ? relaxedQueries(q) : []
  return (
    <div className="space-y-6">
      <PageMeta title={q ? t('messages.searchResults', { query: q }) : t('search.title')} noindex />
      <PageHero
        title={t('search.title')}
        actions={
          <div role="search" className="flex w-full min-w-0 lg:w-[30rem] lg:shrink-0">
            <SearchInput
              value={q}
              onSearch={search}
              onPendingChange={setPending}
              label={t('search.title')}
              placeholder={t('search.placeholder')}
            />
          </div>
        }
      />
      {!q ? (
        <div className="space-y-4">
          <p className="text-muted-foreground text-sm">{t('search.prompt')}</p>
          {history.length > 0 && (
            <section aria-labelledby="search-history-heading" className="space-y-2">
              <div className="flex items-center gap-3">
                <h2 id="search-history-heading" className="font-bold text-sm">
                  {t('shell.recentSearches')}
                </h2>
                <button
                  type="button"
                  className="rounded-md outline-none focus-visible:ring-3 focus-visible:ring-ring text-link text-sm hover:underline"
                  onClick={() => {
                    clearSearchHistory()
                    setHistory([])
                  }}
                >
                  {t('shell.clearSearches')}
                </button>
              </div>
              <ul className="flex flex-wrap gap-2">
                {history.map((item) => (
                  <li key={item}>
                    <button
                      type="button"
                      onClick={() => search(item)}
                      className="inline-flex items-center gap-1.5 bg-card hover:bg-muted px-3 border rounded-full outline-none focus-visible:ring-3 focus-visible:ring-ring h-8 text-sm"
                    >
                      <ClockCounterClockwiseIcon
                        aria-hidden="true"
                        className="size-3.5 text-muted-foreground"
                      />
                      {item}
                    </button>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      ) : (
        <>
          <nav
            aria-label={t('search.kinds')}
            className="flex gap-2 -mx-1 px-1 py-1 overflow-x-auto [scrollbar-width:none]"
          >
            {searchTabs.map((name) => (
              <button
                key={name}
                type="button"
                aria-current={tab === name ? 'page' : undefined}
                data-accent={name === 'official' || name === 'fanmade' ? name : undefined}
                onClick={() =>
                  setParams((current) => {
                    const next = new URLSearchParams(current)
                    if (name === 'all') next.delete('tab')
                    else next.set('tab', name)
                    return next
                  })
                }
                className={cn(
                  'inline-flex items-center gap-1.5 px-3.5 border rounded-full outline-none focus-visible:ring-3 focus-visible:ring-ring h-9 font-semibold text-sm whitespace-nowrap shrink-0 transition-colors',
                  tab === name
                    ? 'border-foreground bg-foreground text-background'
                    : 'bg-card hover:bg-muted',
                )}
              >
                {labels[name]}
                {found[name] !== undefined && (
                  <span
                    className={cn('text-xs tabular-nums', tab !== name && 'text-muted-foreground')}
                  >
                    {found[name]}
                  </span>
                )}
              </button>
            ))}
          </nav>
          {failed && (
            <p role="status" className="text-muted-foreground text-sm">
              {t('search.partial')}
            </p>
          )}
          {tab === 'all' && site.direct.length > 0 && (
            <Section title={t('search.direct')}>
              <div className="space-y-3" data-testid="search-direct">
                {site.direct.some((hit) => hit.kind === 'chart') && (
                  <div className="song-grid">
                    {site.direct.map((hit) =>
                      hit.kind === 'chart' ? (
                        <SongTile
                          key={`${hit.source}/${hit.chart.id}`}
                          source={hit.source}
                          chart={hit.chart}
                        />
                      ) : null,
                    )}
                  </div>
                )}
                {directDans.size > 0 && (
                  <div className={rowsClass}>
                    {site.direct.map((hit) =>
                      hit.kind === 'dan' ? <DanRow key={hit.dan.id} dan={hit.dan} /> : null,
                    )}
                  </div>
                )}
              </div>
            </Section>
          )}
          {tab === 'all' && pages.length > 0 && (
            <Section title={t('shell.pages')} count={pages.length}>
              <div className={rowsClass} data-testid="search-pages">
                {pages.map((found) => (
                  <PageRow key={found.page.key} {...found} />
                ))}
              </div>
            </Section>
          )}
          {/* The songs lead the page; the rest comes under them as it is read. */}
          {charts.some((list) => !list) && !site.settled && (
            <div className="song-grid" aria-label={t('search.searching')} aria-busy="true">
              {Array.from({ length: few }, (_, n) => (
                <Skeleton key={n} className="rounded-[20px] aspect-[3/4]" />
              ))}
            </div>
          )}
          {nothing && (
            <EmptyState title={t('search.none', { q })}>
              {tab === 'all' && (
                <p className="text-muted-foreground text-sm">
                  {t(related.length ? 'search.related' : 'search.tryOther')}
                </p>
              )}
            </EmptyState>
          )}
          {related.map((part) => (
            <Related key={part} query={part} />
          ))}
          {searchSources.map((source, index) => {
            const list = charts[index]
            if (!shows(source) || !list?.items.length) return null
            const shown = tab === 'all' ? list.items.slice(0, few) : list.items
            return (
              <Section
                key={source}
                title={<SourceTag source={source} />}
                count={list.total}
                more={
                  list.total > shown.length
                    ? {
                        href: `/${source}/?${new URLSearchParams({ q })}`,
                        label: t('search.allIn', { source: labels[source], n: list.total }),
                      }
                    : undefined
                }
              >
                <div className="song-grid" data-testid={`search-${source}`}>
                  {shown.map((chart) => (
                    <SongTile key={chart.id} source={source} chart={chart} />
                  ))}
                </div>
              </Section>
            )
          })}
          {shows('dans') && dans.length > 0 && (
            <Section title={labels.dans} count={site.dans.length}>
              <div className={rowsClass} data-testid="search-dans">
                {some(dans).map((dan) => (
                  <DanRow key={dan.id} dan={dan} />
                ))}
              </div>
            </Section>
          )}
          {shows('playlists') && !!found.playlists && (
            <Section title={labels.playlists} count={found.playlists}>
              <div className={rowsClass} data-testid="search-playlists">
                {some(
                  searchSources.flatMap((source, index) =>
                    (playlists[index].data ?? []).map((playlist) => ({ source, playlist })),
                  ),
                ).map(({ source, playlist }) => (
                  <PlaylistRow
                    key={`${source}/${playlist.id}`}
                    source={source}
                    playlist={playlist}
                  />
                ))}
              </div>
            </Section>
          )}
          {shows('titles') && site.titles.length > 0 && (
            <Section title={labels.titles} count={site.titles.length}>
              <div className={rowsClass} data-testid="search-titles">
                {some(site.titles).map((title) => (
                  <TitleRow key={title.id} title={title} />
                ))}
              </div>
            </Section>
          )}
          {shows('events') && site.events.length > 0 && (
            <Section title={labels.events} count={site.events.length}>
              <div className={rowsClass} data-testid="search-events">
                {some(site.events).map(({ source, event }) => (
                  <EventRow key={`${source}/${event.id}`} source={source} event={event} />
                ))}
              </div>
            </Section>
          )}
          {shows('players') && !!players.data?.items.length && (
            <Section
              title={labels.players}
              count={players.data.total}
              more={
                players.data.total > (tab === 'all' ? fewRows : players.data.items.length)
                  ? {
                      href: `/players?${new URLSearchParams({ q })}`,
                      label: t('search.allPlayers', { n: players.data.total }),
                    }
                  : undefined
              }
            >
              <div className={rowsClass} data-testid="search-players">
                {some(players.data.items).map((user) => (
                  <PublicUserCard key={user.id} user={user} sort="active" />
                ))}
              </div>
            </Section>
          )}
        </>
      )}
    </div>
  )
}
