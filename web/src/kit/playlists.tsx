import { useCallback, useEffect, useRef, useState } from 'react'
import { PlayerLink } from './components/player-link'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeftIcon,
  HeartIcon,
  MountainsIcon,
  PlaylistIcon,
  PlusIcon,
  SortDescendingIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from './api/client'
import { endpoints } from './api/endpoints'
import type { ChartBase, Playlist } from './api/types'
import { chartText } from './chart-language'
import { moved } from './drag-order'
import { keepingFocus } from './keeping-focus'
import { latestOnly } from './latest-only'
import { SiteChartCard } from './components/chart-card'
import { ChoiceSelect } from './components/choice-select'
import { SearchInput } from './components/search-input'
import { Badge } from './components/ui/badge'
import { Button, buttonVariants } from './components/ui/button'
import { Card } from './components/ui/card'
import { DialogClose } from './components/ui/dialog'
import { Skeleton } from './components/ui/skeleton'
import { UserAvatar } from './components/user-avatar'
import { cn } from './lib/utils'
import { SourceTag } from './components/source-tag'
import { PageHero } from './components/page-hero'
import { Pager } from './components/pager'
import { SOURCE } from './source'
import { Modal, Notice } from './notifications'
import { useNotification } from './notification-context'
import { useSession } from './session'
import {
  invalidatePlaylistLists,
  invalidatePlaylists,
  playlistKeys,
  playlistQueries,
} from './queries/playlists'
import { queryClient } from './query/client'
import { PlaylistOrderBar, PlaylistSongOrder } from './playlist-order'
import { PlaylistSongSearchDialog } from './playlist-song-search'
import { usePageMeta, type PageMetaProps } from './head'
import { canonicalFileUrl } from './distribution'
import type { TFunction } from 'i18next'
import {
  usePlaylistText,
  playlistCoverSource,
  PlaylistFacts,
  PlaylistCard,
  PlaylistGrid,
  PlaylistGridSkeleton,
  emptyStateClassName,
} from './components/playlist-card'
import { useCardCover } from './components/card-cover'
import { PlaylistDialog, PlaylistCoverDialog, PlaylistScenePresetDialog } from './playlist-dialogs'

const sorts = ['updated', 'newest', 'favorites'] as const
type Sort = (typeof sorts)[number]

// Public playlists, optionally of one user, with search, order and paging kept
// in the address unless the list is embedded in another page.
function PublicPlaylists({ ownerId }: { ownerId?: string }) {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const [local, setLocal] = useState({ q: '', sort: 'updated' as Sort, page: 1 })
  const requested = params.get('sort') as Sort
  const state = ownerId
    ? local
    : {
        q: params.get('q') || '',
        sort: sorts.includes(requested) ? requested : 'updated',
        page: Math.min(10000, Math.max(1, Math.floor(Number(params.get('page')) || 1))),
      }
  const { q, sort, page } = state
  const update = useCallback(
    (values: Partial<typeof local>) => {
      if (ownerId) return setLocal((current) => ({ ...current, page: 1, ...values }))
      setParams(
        (current) => {
          const next = new URLSearchParams(current)
          next.set('page', '1')
          for (const [key, value] of Object.entries(values)) {
            if (value) next.set(key, String(value))
            else next.delete(key)
          }
          return next
        },
        { replace: 'q' in values },
      )
    },
    [ownerId, setParams],
  )
  const search = useCallback((query: string) => update({ q: query }), [update])
  const list = useQuery(
    playlistQueries.list({ q, sort, page, ...(ownerId ? { owner: ownerId } : {}) }),
  )
  const data = list.data
  // What was read before stays on show when reading it again fails.
  const error = data ? '' : (list.error?.message ?? '')
  // Another page or search is on its way: what is shown is the one before.
  const loading = list.isPlaceholderData
  const [searchPending, setSearchPending] = useState(false)
  const busy = loading || searchPending
  return (
    <>
      <div
        role="search"
        aria-label={t('playlists.search')}
        className="flex flex-col gap-3 sm:flex-row sm:items-center"
      >
        <SearchInput
          value={q}
          onSearch={search}
          onPendingChange={setSearchPending}
          label={t('playlists.search')}
          placeholder={t('playlists.searchPlaceholder')}
        />
        <div className="shrink-0 [&_[data-slot=select-trigger]]:w-full sm:[&_[data-slot=select-trigger]]:w-auto">
          <ChoiceSelect
            label={t('playlists.sort')}
            value={sort}
            prefix={
              <SortDescendingIcon aria-hidden="true" className="size-4 text-muted-foreground" />
            }
            items={[
              { value: 'updated', label: t('playlists.sortUpdated') },
              { value: 'newest', label: t('playlists.sortNewest') },
              { value: 'favorites', label: t('playlists.sortFavorites') },
            ]}
            onValueChange={(value) => update({ sort: value as Sort })}
          />
        </div>
      </div>
      <p className="text-sm text-muted-foreground" role="status" aria-live="polite">
        {busy
          ? t('playlists.loading')
          : error
            ? ''
            : t('playlists.total', { total: data?.total ?? 0 })}
      </p>
      {error ? (
        <Notice>{error}</Notice>
      ) : !data ? (
        <PlaylistGridSkeleton />
      ) : (
        <>
          <div className={cn('transition-opacity', busy && 'opacity-60')}>
            <PlaylistGrid
              items={data.items}
              empty={
                <h2 className="text-base font-extrabold">
                  {q
                    ? t('playlists.emptySearch')
                    : ownerId
                      ? t('playlists.emptyUser')
                      : t('playlists.empty')}
                </h2>
              }
            />
          </div>
          <Pager
            label={t('playlists.pagination')}
            page={page}
            pages={Math.ceil(data.total / data.pageSize)}
            onPage={(to) => update({ page: to })}
          />
        </>
      )}
    </>
  )
}

export function PlaylistsPage() {
  const { t } = useTranslation()
  const session = useSession()
  const navigate = useNavigate()
  const [creating, setCreating] = useState(false)
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [])
  // The personal system playlist appears once the session is known.
  const { data: systems = [] } = useQuery({
    ...playlistQueries.system(),
    enabled: !session.loading,
  })
  usePageMeta({ title: t('playlists.plaza'), description: t('meta.playlists') })
  return (
    <section className="space-y-8" aria-labelledby="playlists-heading">
      <PageHero
        id="playlists-heading"
        title={t('playlists.plaza')}
        actions={
          <div className="flex flex-wrap gap-3">
            <Link className={buttonVariants({ variant: 'outline' })} to="/me/playlists">
              <PlaylistIcon aria-hidden="true" />
              {t('playlists.mine')}
            </Link>
            {session.user && (
              <Button onClick={() => setCreating(true)}>
                <PlusIcon aria-hidden="true" />
                {t('playlists.create')}
              </Button>
            )}
          </div>
        }
      />
      {systems.length > 0 && (
        <section className="space-y-4" aria-labelledby="system-playlists-heading">
          <h2 id="system-playlists-heading" className="text-xl font-extrabold tracking-tight">
            {t('playlists.systemSection')}
          </h2>
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {systems.map((playlist) => (
              <PlaylistCard key={playlist.id} playlist={playlist} />
            ))}
          </div>
        </section>
      )}
      <PublicPlaylists />
      {creating && (
        <PlaylistDialog
          onDismiss={() => setCreating(false)}
          onSaved={(playlist) => navigate(`/playlists/${encodeURIComponent(playlist.id)}`)}
        />
      )}
    </section>
  )
}

export function MyPlaylistsPage() {
  const { t } = useTranslation()
  usePageMeta({ title: t('playlists.mine'), noindex: true })
  const session = useSession()
  const navigate = useNavigate()
  const [creating, setCreating] = useState(false)
  const mine = useQuery({ ...playlistQueries.mine(), enabled: !!session.user })
  const data = mine.data
  const error = data ? '' : (mine.error?.message ?? '')
  if (!session.user)
    return (
      <div className={emptyStateClassName}>
        <h1 className="text-2xl font-extrabold sm:text-3xl">{t('playlists.mine')}</h1>
        <p>{session.loading ? t('messages.loadingAccount') : t('playlists.signInToManage')}</p>
        {!session.loading && (
          <Link className={buttonVariants()} to="/login">
            {t('messages.signIn')}
          </Link>
        )}
      </div>
    )
  return (
    <section className="space-y-8" aria-labelledby="my-playlists-heading">
      <div className="flex flex-col justify-between gap-5 sm:flex-row sm:items-end">
        <div className="space-y-1.5">
          <h1
            id="my-playlists-heading"
            className="text-4xl leading-[1.1] font-extrabold tracking-tight sm:text-5xl"
          >
            {t('playlists.mine')}
          </h1>
        </div>
        <div className="flex flex-wrap gap-3">
          <Link className={buttonVariants({ variant: 'outline' })} to="/playlists">
            {t('playlists.plaza')}
          </Link>
          <Button
            disabled={!data || data.owned.length >= data.maxPlaylists}
            onClick={() => setCreating(true)}
          >
            <PlusIcon aria-hidden="true" />
            {t('playlists.create')}
          </Button>
        </div>
      </div>
      {error ? (
        <Notice>{error}</Notice>
      ) : !data ? (
        <PlaylistGridSkeleton />
      ) : (
        <>
          <section className="space-y-4" aria-labelledby="owned-playlists-heading">
            <h2 id="owned-playlists-heading" className="text-xl font-extrabold tracking-tight">
              {t('playlists.owned')}{' '}
              <span className="text-muted-foreground">{data.owned.length}</span>
            </h2>
            <PlaylistGrid
              items={data.owned}
              empty={<h3 className="text-base font-extrabold">{t('playlists.emptyOwned')}</h3>}
            />
          </section>
          <section className="space-y-4" aria-labelledby="favorite-playlists-heading">
            <h2 id="favorite-playlists-heading" className="text-xl font-extrabold tracking-tight">
              {t('playlists.favorites')}{' '}
              <span className="text-muted-foreground">{data.favorites.length}</span>
            </h2>
            <PlaylistGrid
              items={data.favorites}
              empty={<h3 className="text-base font-extrabold">{t('playlists.emptyFavorites')}</h3>}
            />
          </section>
        </>
      )}
      {creating && (
        <PlaylistDialog
          onDismiss={() => setCreating(false)}
          onSaved={(playlist) => navigate(`/playlists/${encodeURIComponent(playlist.id)}`)}
        />
      )}
    </section>
  )
}

/** What a playlist's page says of it to search engines and link cards. */
function playlistMeta(
  playlist: Playlist,
  text: { name: string; description: string },
  t: TFunction,
): PageMetaProps {
  const songs = t('playlists.songCount', { count: playlist.chartCount })
  const owner = playlist.owner?.nickname
  return {
    title: text.name,
    description:
      text.description.trim() ||
      (owner
        ? t('meta.playlistBy', { name: text.name, owner, songs })
        : t('meta.playlist', { name: text.name, songs })),
    // A link card's picture is an absolute address every reader can load: the canonical one.
    image: canonicalFileUrl(playlistCoverSource(playlist)) || undefined,
    type: 'music.playlist',
    // A private playlist is its owner's alone.
    noindex: !playlist.public && !playlist.system,
  }
}

export function PlaylistPage() {
  const { id = '' } = useParams()
  const userId = useSession().user?.id
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [id])
  // An open dialog or arrangement belongs to one playlist as one player sees it.
  return <PlaylistView key={`${id}/${userId ?? ''}`} id={id} />
}

/** The songs as they were before a change, to go back to. */
type Undo = { charts: ChartBase[]; /** The song moved one place by the keyboard. */ step?: string }

function PlaylistView({ id }: { id: string }) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const navigate = useNavigate()
  const { notify } = useNotification()
  const playlistText = usePlaylistText()
  const [busy, setBusy] = useState(false)
  const [deleted, setDeleted] = useState(false)
  const [dialog, setDialog] = useState<'' | 'edit' | 'cover' | 'delete' | 'songs' | 'scenePreset'>(
    '',
  )
  const [arranging, setArranging] = useState(false)
  // The songs as just changed, shown until the server has them.
  const [pending, setPending] = useState<ChartBase[] | null>(null)
  const [orders] = useState(latestOnly)
  const [undos, setUndos] = useState<Undo[]>([])
  const [arranged, setArranged] = useState('')
  const arrangeButton = useRef<HTMLButtonElement>(null)
  const undoButton = useRef<HTMLButtonElement>(null)
  const doneButton = useRef<HTMLButtonElement>(null)
  // A private playlist loads once the session is known.
  const read = useQuery({
    ...playlistQueries.detail(id),
    enabled: !session.loading && !deleted,
  })
  const playlist = read.data ?? null
  // What was read before stays on show when reading it again fails.
  const error = playlist ? '' : (read.error?.message ?? '')
  // Called before the early returns below, like every hook here.
  const cover = useCardCover(playlist ? playlistCoverSource(playlist) : undefined)
  const userId = session.user?.id
  usePageMeta(playlist ? playlistMeta(playlist, playlistText(playlist), t) : {})
  const back = (
    <Link
      to="/playlists"
      className="inline-flex items-center gap-2 text-sm text-link hover:underline"
    >
      <ArrowLeftIcon aria-hidden="true" className="size-4 shrink-0" />
      {t('playlists.back')}
    </Link>
  )
  if (error)
    return (
      <section className="space-y-6">
        {back}
        <Card role="alert" className="border-destructive p-6 text-destructive shadow-none">
          {error}
        </Card>
      </section>
    )
  if (!playlist)
    return (
      <section className="space-y-6" role="status" aria-label={t('playlists.loading')}>
        {back}
        <Skeleton className="h-56 rounded-[20px]" />
        <PlaylistGridSkeleton />
      </section>
    )
  const text = playlistText(playlist)
  const charts = pending ?? playlist.charts ?? []
  const owned = !playlist.system && !!userId && playlist.ownerId === userId
  // An administrator may remove someone else's public playlist, or choose its play backdrop.
  const moderated = !playlist.system && !owned && !!session.user?.isAdmin && playlist.public
  const key = playlistKeys.detail(id)
  const setPlaylist = async (next: Playlist) => {
    // An answer already on its way was read before this change, and must not undo it.
    await queryClient.cancelQueries({ queryKey: key })
    queryClient.setQueryData(key, next)
  }
  // What the server now holds takes the place of what was shown ahead of it.
  const saved = async (next: ChartBase[]) => {
    await queryClient.cancelQueries({ queryKey: key })
    queryClient.setQueryData<Playlist>(
      key,
      (current) => current && { ...current, charts: next, chartCount: next.length },
    )
  }
  const settle = (next: ChartBase[]) => {
    setPending((current) => (current === next ? null : current))
    void invalidatePlaylists()
  }
  const failed = (error: unknown) => {
    notify((error as Error).message, 'error')
    setUndos([])
    setArranged('')
  }
  // Each change is shown and sent at once; a failure goes back to what the server holds.
  // Adding and removing wait for their answer, one at a time.
  const change = async (next: ChartBase[], request: () => Promise<unknown>) => {
    setPending(next)
    setBusy(true)
    await orders.settled()
    try {
      await request()
      await saved(next)
    } catch (e) {
      failed(e)
    } finally {
      settle(next)
      setBusy(false)
    }
  }
  const sendOrder = (next: ChartBase[]) =>
    api(
      endpoints.playlistOrder(playlist.id),
      jsonRequest('PUT', { chartIds: next.map((item) => item.id) }, session.csrfToken),
    )
  const sendSong = (chart: ChartBase, method: 'PUT' | 'DELETE') =>
    api(endpoints.playlistItem(playlist.id, chart.id), {
      method,
      headers: { 'X-CSRF-Token': session.csrfToken },
    })
  // An order is sent whole, so the next move need not wait: the newest order is the one that counts.
  const reorder = async (next: ChartBase[]) => {
    setPending(next)
    try {
      if (!(await orders.run(() => sendOrder(next)))) return
      await saved(next)
    } catch (e) {
      failed(e)
    }
    settle(next)
  }
  const addSong = (chart: ChartBase) =>
    void change([...charts, chart], () => sendSong(chart, 'PUT'))
  const removeSong = (chart: ChartBase) =>
    void change(
      charts.filter((item) => item.id !== chart.id),
      () => sendSong(chart, 'DELETE'),
    )
  const titleOf = (chart: ChartBase) => chartText(chart, i18n.resolvedLanguage).title
  const moveArranged = (chart: ChartBase, to: number, step: boolean) => {
    const from = charts.findIndex((item) => item.id === chart.id)
    if (from < 0 || from === to) return
    // Steps of one song in a row are one change to take back.
    if (!step || undos.at(-1)?.step !== chart.id)
      setUndos([...undos, { charts, step: step ? chart.id : undefined }])
    setArranged(t('playlists.moved', { title: titleOf(chart), position: to + 1 }))
    void reorder(moved(charts, from, to))
  }
  const removeArranged = (chart: ChartBase) => {
    setUndos([...undos, { charts }])
    setArranged(t('playlists.removed', { title: titleOf(chart) }))
    removeSong(chart)
  }
  const undo = () => {
    const last = undos.at(-1)
    if (!last || busy) return
    setUndos(undos.slice(0, -1))
    setArranged(t('playlists.undone'))
    const held = new Set(charts.map((chart) => chart.id))
    const known = new Set(last.charts.map((chart) => chart.id))
    const missing = last.charts.filter((chart) => !held.has(chart.id))
    // Songs added since stay, at the end where they were put.
    const next = [...last.charts, ...charts.filter((chart) => !known.has(chart.id))]
    if (!missing.length) return void reorder(next)
    void change(next, async () => {
      for (const chart of missing) await sendSong(chart, 'PUT')
      await sendOrder(next)
    })
  }
  const arrange = () => {
    keepingFocus(
      () => setArranging(true),
      () => [doneButton.current],
      { preventScroll: true },
    )
    // On a phone the list starts under everything said of the playlist.
    const button = doneButton.current
    if (button && button.getBoundingClientRect().top > window.innerHeight / 2)
      button.scrollIntoView({ block: 'start' })
  }
  const stopArranging = () =>
    keepingFocus(
      () => {
        setArranging(false)
        setUndos([])
        setArranged('')
      },
      () => [arrangeButton.current],
      { preventScroll: true },
    )
  const toggleFavorite = async () => {
    setBusy(true)
    try {
      const result = await api<{ favorited: boolean; favoriteCount: number }>(
        endpoints.playlistFavorite(playlist.id),
        {
          method: playlist.favorited ? 'DELETE' : 'PUT',
          headers: { 'X-CSRF-Token': session.csrfToken },
        },
      )
      await setPlaylist({ ...playlist, ...result })
      void invalidatePlaylistLists()
    } catch (e) {
      notify((e as Error).message, 'error')
    } finally {
      setBusy(false)
    }
  }
  const remove = async () => {
    setBusy(true)
    try {
      await api(endpoints.playlist(playlist.id), {
        method: 'DELETE',
        headers: { 'X-CSRF-Token': session.csrfToken },
      })
      // Nothing more is asked of it, and no later visit is shown it from memory.
      setDeleted(true)
      queryClient.removeQueries({ queryKey: key })
      void invalidatePlaylistLists()
      notify(t('playlists.deleted'), 'success')
      navigate(owned ? '/me/playlists' : '/playlists')
    } catch (e) {
      notify((e as Error).message, 'error')
      setBusy(false)
      setDialog('')
    }
  }
  return (
    <section className="space-y-6" aria-labelledby="playlist-heading">
      {back}
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,19rem)_minmax(0,1fr)]">
        <div className="flex min-w-0 flex-col gap-4 lg:sticky lg:top-24">
          <div className="flex aspect-square w-44 items-center justify-center overflow-hidden rounded-[28px] bg-secondary text-secondary-foreground shadow-elev-1 sm:w-56 lg:w-full">
            {cover.source ? (
              <img
                src={cover.source}
                alt={t('playlists.coverAlt', { name: text.name })}
                className="size-full object-cover"
                onError={cover.onError}
              />
            ) : (
              <PlaylistIcon className="size-1/3" aria-hidden="true" />
            )}
          </div>
          <div className="flex flex-wrap gap-2">
            {owned ? (
              <>
                <Button disabled={busy} onClick={() => setDialog('edit')}>
                  {t('playlists.edit')}
                </Button>
                <Button variant="outline" disabled={busy} onClick={() => setDialog('songs')}>
                  <PlusIcon aria-hidden="true" />
                  {t('playlists.addSongs')}
                </Button>
                <Button variant="outline" disabled={busy} onClick={() => setDialog('cover')}>
                  {t('playlists.changeCover')}
                </Button>
                {charts.length > 0 && !arranging && (
                  <Button ref={arrangeButton} variant="outline" disabled={busy} onClick={arrange}>
                    {t('playlists.arrange')}
                  </Button>
                )}
              </>
            ) : (
              !playlist.system &&
              userId && (
                <Button
                  variant={playlist.favorited ? 'secondary' : 'default'}
                  disabled={busy}
                  aria-pressed={playlist.favorited}
                  onClick={() => void toggleFavorite()}
                >
                  <HeartIcon weight={playlist.favorited ? 'fill' : 'bold'} aria-hidden="true" />
                  {playlist.favorited ? t('playlists.unfavorite') : t('playlists.favorite')}
                </Button>
              )
            )}
            {moderated && (
              <Button variant="ghost" disabled={busy} onClick={() => setDialog('scenePreset')}>
                {t('playlists.changeScenePreset')}
              </Button>
            )}
            {(owned || moderated) && (
              <Button
                variant="ghost"
                className="text-destructive hover:text-destructive"
                disabled={busy}
                onClick={() => setDialog('delete')}
              >
                {t('playlists.delete')}
              </Button>
            )}
          </div>
        </div>
        <div className="min-w-0 space-y-6">
          <header className="space-y-2.5">
            <div className="flex flex-wrap items-center gap-2">
              <SourceTag source={SOURCE} />
              <PlaylistFacts playlist={playlist} />
              {playlist.scenePreset && (
                <Badge variant="outline" title={t('playlists.scenePresetHelp')}>
                  <MountainsIcon aria-hidden="true" />
                  {t('playlists.scenePresetBadge', { name: playlist.scenePreset })}
                </Badge>
              )}
            </div>
            <h1
              id="playlist-heading"
              className="text-3xl leading-[1.18] font-extrabold tracking-tight wrap-anywhere sm:text-4xl"
            >
              {text.name}
            </h1>
            {text.description && (
              <p className="max-w-3xl text-sm leading-relaxed whitespace-pre-line text-muted-foreground wrap-anywhere">
                {text.description}
              </p>
            )}
            {playlist.owner && (
              <p className="flex min-w-0 items-center gap-2 text-sm">
                <span className="text-muted-foreground">{t('playlists.creator')}</span>
                <PlayerLink
                  id={playlist.owner.id}
                  className="flex min-w-0 items-center gap-2 font-medium hover:text-link"
                >
                  <UserAvatar
                    nickname={playlist.owner.nickname || t('messages.unknownMember')}
                    avatarPath={playlist.owner.avatarPath}
                    className="size-6 shrink-0"
                    fallbackClassName="text-xs"
                  />
                  <span className="truncate">
                    {playlist.owner.nickname || t('messages.unknownMember')}
                  </span>
                </PlayerLink>
              </p>
            )}
          </header>
          {arranging && (
            <PlaylistOrderBar
              message={arranged}
              saving={!!pending}
              canUndo={undos.length > 0}
              undoButton={undoButton}
              doneButton={doneButton}
              onUndo={undo}
              onDone={stopArranging}
            />
          )}
          {charts.length === 0 ? (
            <div className={emptyStateClassName}>
              <h2 className="text-base font-extrabold">{t('playlists.emptySongs')}</h2>
              {owned && <p>{t('playlists.emptySongsOwner')}</p>}
              {owned && (
                <Button variant="outline" onClick={() => setDialog('songs')}>
                  <PlusIcon aria-hidden="true" />
                  {t('playlists.addSongs')}
                </Button>
              )}
            </div>
          ) : arranging ? (
            <PlaylistSongOrder
              charts={charts}
              locked={busy}
              emptied={undoButton}
              onMove={moveArranged}
              onRemove={removeArranged}
            />
          ) : (
            <div className="song-grid">
              {charts.map((chart) => (
                <SiteChartCard key={chart.id} chart={chart} />
              ))}
            </div>
          )}
        </div>
      </div>
      {dialog === 'songs' && owned && (
        <PlaylistSongSearchDialog
          charts={charts}
          disabled={busy}
          // While arranging, a song taken out here is a change to take back like any other.
          onToggle={(chart, listed) =>
            !listed ? addSong(chart) : arranging ? removeArranged(chart) : removeSong(chart)
          }
          onDismiss={() => setDialog('')}
        />
      )}
      {dialog === 'edit' && (
        <PlaylistDialog
          playlist={playlist}
          onDismiss={() => setDialog('')}
          onSaved={(saved) => void setPlaylist({ ...saved, charts, chartCount: charts.length })}
        />
      )}
      {dialog === 'scenePreset' && moderated && (
        <PlaylistScenePresetDialog
          playlist={playlist}
          onDismiss={() => setDialog('')}
          onSaved={(saved) => void setPlaylist({ ...saved, charts, chartCount: charts.length })}
        />
      )}
      {dialog === 'cover' && (
        <PlaylistCoverDialog
          playlist={playlist}
          onDismiss={() => setDialog('')}
          onSaved={({ coverHash, songListCoverPath }) =>
            void setPlaylist({
              ...playlist,
              coverHash: coverHash || undefined,
              songListCoverPath: songListCoverPath || undefined,
            })
          }
        />
      )}
      {dialog === 'delete' && (
        <Modal
          title={t('playlists.deleteTitle')}
          busy={busy}
          alert
          onDismiss={() => setDialog('')}
          actions={
            <>
              <DialogClose render={<Button type="button" variant="outline" />} disabled={busy}>
                {t('messages.cancel')}
              </DialogClose>
              <Button variant="destructive" disabled={busy} onClick={() => void remove()}>
                {busy ? t('messages.deleting') : t('messages.confirmDeletion')}
              </Button>
            </>
          }
        >
          {t('playlists.deleteDescription')}
        </Modal>
      )}
    </section>
  )
}
