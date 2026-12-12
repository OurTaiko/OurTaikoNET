import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useQueries, useQuery } from '@tanstack/react-query'
import { CaretRightIcon, ClockCounterClockwiseIcon } from '@phosphor-icons/react'
import { EmptyState } from '@sitekit/components/empty-state'
import { PageHero } from '@sitekit/components/page-hero'
import { PublicUserCard } from '@sitekit/components/public-user-card'
import { SearchInput } from '@sitekit/components/search-input'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { PageMeta } from '@sitekit/head'
import { cn } from '@sitekit/lib/utils'
import { chartQueries } from '@sitekit/queries/charts'
import { directoryQuery } from '@sitekit/queries/directory'
import { clearSearchHistory, readSearchHistory, rememberSearch } from '@sitekit/search-history'
import type { SourceId } from '@sitekit/source'
import type { Playlist } from '@sitekit/api/types'
import { SongTile, SourceTag } from '@players/components/song-tile'
import { PlaylistCover, playlistPage } from '@players/featured'
import { playerQueries } from '@players/queries'

// The official songs first: a name typed here is most often one of theirs.
const sources: SourceId[] = ['official', 'fanmade']
export const searchTabs = ['all', 'official', 'fanmade', 'playlists', 'players'] as const
type Tab = (typeof searchTabs)[number]

// A source's page of charts, and how many of it the tab of everything shows.
const chartsAsked = 24
const few = 6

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
    <a
      href={playlistPage(source, playlist.id)}
      data-accent={source}
      className="flex items-center gap-3 bg-card shadow-elev-1 hover:shadow-elev-2 p-3 rounded-[20px] outline-none focus-visible:ring-3 focus-visible:ring-ring min-w-0 transition-shadow"
    >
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

/**
 * The whole site searched for one text: the songs of both sources (named exactly so first),
 * their public playlists and the players, each under a tab that counts what it found. The top
 * bar's search box comes here; a source's own list and filters are a link away.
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
  const charts = useQueries({
    queries: sources.map((source) => ({
      ...chartQueries.list(
        { q, page: 1, pageSize: chartsAsked, order: 'relevance' },
        false,
        source,
      ),
      enabled: !!q,
      // Never another search's songs under this one's name.
      placeholderData: undefined,
    })),
  })
  const playlists = useQueries({
    queries: sources.map((source) => ({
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
  const found: Record<Tab, number | undefined> = {
    official: charts[0].data?.total,
    fanmade: charts[1].data?.total,
    playlists: playlists.every((list) => list.data)
      ? playlists.reduce((sum, list) => sum + (list.data?.length ?? 0), 0)
      : undefined,
    players: players.data?.total,
    all: undefined,
  }
  const settled =
    charts.every((list) => !list.isPending) &&
    playlists.every((list) => !list.isPending) &&
    !players.isPending
  // Nothing under the chosen tab; under the tab of everything, nothing of any kind.
  const nothing =
    settled &&
    !pending &&
    (tab === 'all' ? searchTabs.every((name) => name === 'all' || !found[name]) : !found[tab])
  const failed =
    charts.some((list) => list.isError) || playlists.some((list) => list.isError) || players.isError
  const labels: Record<Tab, string> = {
    all: t('search.all'),
    official: t('shell.official'),
    fanmade: t('shell.fanmade'),
    playlists: t('shell.playlists'),
    players: t('shell.players'),
  }
  const shows = (name: Tab) => tab === 'all' || tab === name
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
          {/* The songs lead the page; the playlists and players come under them as they are read. */}
          {charts.some((list) => list.isPending) && (
            <div className="song-grid" aria-label={t('search.searching')} aria-busy="true">
              {Array.from({ length: few }, (_, n) => (
                <Skeleton key={n} className="rounded-[20px] aspect-[3/4]" />
              ))}
            </div>
          )}
          {nothing && <EmptyState title={t('search.none', { q })} />}
          {sources.map((source, index) => {
            const list = charts[index].data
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
          {shows('playlists') && !!found.playlists && (
            <Section title={labels.playlists} count={found.playlists}>
              <div
                className="gap-3 grid grid-cols-[repeat(auto-fill,minmax(min(18rem,100%),1fr))]"
                data-testid="search-playlists"
              >
                {sources
                  .flatMap((source, index) =>
                    (playlists[index].data ?? []).map((playlist) => ({ source, playlist })),
                  )
                  .slice(0, tab === 'all' ? 4 : undefined)
                  .map(({ source, playlist }) => (
                    <PlaylistRow
                      key={`${source}/${playlist.id}`}
                      source={source}
                      playlist={playlist}
                    />
                  ))}
              </div>
            </Section>
          )}
          {shows('players') && !!players.data?.items.length && (
            <Section
              title={labels.players}
              count={players.data.total}
              more={
                players.data.total > (tab === 'all' ? 4 : players.data.items.length)
                  ? {
                      href: `/players?${new URLSearchParams({ q })}`,
                      label: t('search.allPlayers', { n: players.data.total }),
                    }
                  : undefined
              }
            >
              <div
                className="gap-3 grid grid-cols-[repeat(auto-fill,minmax(min(18rem,100%),1fr))]"
                data-testid="search-players"
              >
                {players.data.items.slice(0, tab === 'all' ? 4 : undefined).map((user) => (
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
