// The pages both sites share: the chart list, sign-in, a chart's page and the chart manager.
// What a site still has its own of comes from its Site (site.tsx).
import { PlayerLink } from './components/player-link'
import { chartOwners, isChartOwner } from './chart-owners'
import { CollaborationDialog } from './collaborations'
import {
  ChartStatusActions,
  ChartStatusBadge,
  ChartStatusNotice,
  myChartStatuses,
  type MyChartStatus,
} from './chart-status'
import { AddToPlaylistDialog } from './playlist-dialogs'
import { formatLocale, i18n } from './i18n'
import { chartText } from './chart-language'
import { buildChartPackage, packageFilename, saveBlob } from './chart-package'
import { useTranslation } from 'react-i18next'
import { endpoints } from './api/endpoints'
import { DialogClose } from './components/ui/dialog'
import { ChartCover, CoverDialog } from './components/chart-cover'
import { ChartAudioPlayer } from './components/audio-player'
import { buttonVariants, Button } from './components/ui/button'
import { ChartRow } from './components/chart-row'
import { ChartVersions } from './components/chart-versions'
import { LibraryChannels } from './components/library-channels'
import { MyRecord } from './components/my-record'
import { RandomChart } from './components/random-chart'
import { SearchSources } from './components/search-sources'
import { SimilarCharts } from './components/similar-charts'
import { readChartFilters } from './chart-filters'
import { chooseLibraryView, useLibraryView } from './library-view'
import { Skeleton } from './components/ui/skeleton'
import { Card } from './components/ui/card'
import { UserAvatar } from './components/user-avatar'
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQuery, type Updater } from '@tanstack/react-query'
import { queryClient } from './query/client'
import { chartDeleted } from './queries/chart-writes'
import { chartQueries, invalidateChartLists } from './queries/charts'
import {
  DownloadSimpleIcon as Download,
  UploadSimpleIcon as Upload,
  GitBranchIcon,
  ChatCircleIcon,
  CaretRightIcon,
  ListBulletsIcon,
  SquaresFourIcon,
  FileDashedIcon,
  PlaylistIcon,
  PencilSimpleLineIcon,
  PlayIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from './api/client'
import type { ChartBase, Vote, VoteResult } from './api/types'
import { SiteChartCard, formatDuration } from './components/chart-card'
import { formatBpm } from './components/song-cover'
import { blockName, isSupportedCourse, sideName, slotKey, supportsChart } from './courses'
import { defaultDifficulty, hasConstants } from './chart-difficulty'
import { DifficultyConstants, formatConstant } from './difficulty-constants'
import { useSession } from './session'
import { useSite } from './site'
import { scorePage } from './score-page'
import { ChartActivity } from './chart-activity'
import type { ActivityTab } from './chart-activity'
import { Modal, Notice } from './notifications'
import { useNotification } from './notification-context'
import { CategoryLabels } from './categories'
import { ChartTags } from './tags'
import { EventBadge } from './events'
import { CommentSection, chartSubject } from './comments'
import { VoteControl } from './components/vote-control'
import { Tabs, TabsList, TabsTrigger } from './components/ui/tabs'
import { cn } from './lib/utils'
import { coverSource } from './cover'
import { PageHero } from './components/page-hero'
import { Pager } from './components/pager'
import { SourceTag } from './components/source-tag'
import { LevelBox } from './components/difficulty-badges'
import { SOURCE } from './source'
import { EmptyState } from './components/empty-state'
import { ReadProblem } from './components/page-problem'
import { isMissing } from './api/missing'
import { PageMeta, usePageMeta, type PageMetaProps } from './head'
import { canonicalFileUrl } from './distribution'
import type { TFunction } from 'i18next'

// A chart registered without its files yet (OurTaiko Database) has hasFiles false.
type Chart = ChartBase & { hasFiles?: boolean }

// The same in both sources. It divides evenly by the song grid's usual numbers of columns.
const libraryPageSize = 24

export function Library({
  mine = false,
  ownerId,
  embedded = false,
}: {
  mine?: boolean
  /** Only this user's charts, as on their page. */
  ownerId?: string
  /** Inside another page: no page heading. */
  embedded?: boolean
}) {
  const { t } = useTranslation()
  const site = useSite()
  const orderLabels = site.useChartOrderLabels()
  const [params, setParams] = useSearchParams(),
    { user, loading: authLoading } = useSession()
  const [searchPending, setSearchPending] = useState(false)
  const search = useCallback(
    (query: string) => {
      setParams(
        (current) => {
          const next = new URLSearchParams(current)
          if (query) next.set('q', query)
          else next.delete('q')
          next.set('page', '1')
          return next
        },
        { replace: true },
      )
    },
    [setParams],
  )
  const q = params.get('q') || '',
    owner = mine ? '' : ownerId || params.get('owner') || '',
    page = Math.min(10000, Math.max(1, Math.floor(Number(params.get('page')) || 1)))
  const read = {
    ...readChartFilters(params, site.chartOrders),
    ...site.readExtraFilters?.(params),
  }
  // "played" and "following" go by the viewer's own plays and follows: nobody's until someone
  // is signed in.
  const filters = user ? read : { ...read, played: '', following: '' }
  const matching = { q, owner, ...filters }
  // The user's own charts are all of theirs not deleted, unless narrowed to one status.
  const status: MyChartStatus =
    myChartStatuses.find((value) => value === params.get('status')) ?? 'all'
  const view = useLibraryView()
  const list = useQuery({
    ...chartQueries.list(
      // The rows of the list mode write each chart's constant; the tiles do not.
      {
        ...matching,
        ...(mine && { status }),
        page,
        pageSize: libraryPageSize,
        ...(view === 'list' && { with: 'constants' }),
      },
      mine,
    ),
    enabled: !mine || !!user,
  })
  const data = list.data
  // What was read before stays on show when reading it again fails.
  const error = data ? '' : (list.error?.message ?? '')
  // Another page or search is on its way: what is shown is the one before.
  const loading = list.isPlaceholderData
  if (mine && !user)
    return (
      <EmptyState title={t('messages.myCharts')}>
        {authLoading ? (
          <p className="text-muted-foreground">{t('messages.loadingAccount')}</p>
        ) : (
          <Link className={buttonVariants({ variant: 'default', size: 'default' })} to="/login">
            {t('messages.signIn')}
          </Link>
        )}
      </EmptyState>
    )
  const update = (value: Record<string, string>) =>
    setParams((current) => {
      const next = new URLSearchParams(current)
      next.set('page', '1')
      for (const [key, entry] of Object.entries(value)) {
        if (entry) next.set(key, entry)
        else next.delete(key)
      }
      return next
    })
  const publicSearch = !mine && !owner && !embedded && !!q.trim()
  const filtered =
    !!q ||
    (mine && status !== 'all') ||
    Object.entries(filters).some(([key, value]) => key !== 'order' && value)
  return (
    <>
      {!embedded && <PageMeta title={q ? t('messages.searchResults', { query: q }) : undefined} />}
      {!embedded &&
        (mine ? (
          <h1 className="font-extrabold text-2xl sm:text-3xl">{t('messages.myCharts')}</h1>
        ) : owner ? (
          <>
            <h1 className="font-extrabold text-2xl sm:text-3xl">
              {t('messages.userPublishedCharts')}
            </h1>
            <a href="/players" className="text-sm text-link hover:underline">
              {t('messages.backToUserSquare')}
            </a>
          </>
        ) : (
          <PageHero title={t('messages.exploreCharts')} />
        ))}
      {site.chartSearch({
        query: q,
        filters,
        onSearch: search,
        onPendingChange: setSearchPending,
        onChange: update,
        counts: !mine && !owner,
      })}
      {!mine && !owner && !embedded && (
        <LibraryChannels filters={filters} signedIn={!!user} onChange={update} />
      )}
      {mine && (
        <div
          role="radiogroup"
          aria-label={t('chartStatus.filter')}
          className="flex w-fit flex-wrap gap-0.5 rounded-[18px] bg-muted p-0.5"
        >
          {myChartStatuses.map((value) => (
            <button
              key={value}
              type="button"
              role="radio"
              aria-checked={status === value}
              onClick={() => update({ status: value === 'all' ? '' : value })}
              className="h-8 rounded-full px-3 text-sm font-semibold text-muted-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring aria-checked:bg-card aria-checked:text-foreground aria-checked:shadow-elev-1"
            >
              {t(`chartStatus.${value}`)}
            </button>
          ))}
        </div>
      )}
      <div className="flex flex-wrap items-center justify-between gap-3 [&_h2]:flex [&_h2]:items-center [&_h2]:gap-2 [&_h2_span]:text-muted-foreground">
        <h2 className="text-base font-extrabold">
          {q ? t('messages.searchResults', { query: q }) : orderLabels[filters.order]}
          {!publicSearch && !searchPending && !loading && !error && data && (
            <span>{data.total}</span>
          )}
        </h2>
        <div className="flex flex-wrap items-center gap-3">
          {q && <span className="text-sm text-muted-foreground">{orderLabels[filters.order]}</span>}
          {!mine && !embedded && <RandomChart query={matching} disabled={data?.total === 0} />}
          <div
            role="radiogroup"
            aria-label={t('discovery.view')}
            className="flex gap-0.5 rounded-full bg-muted p-0.5"
          >
            {(
              [
                ['grid', SquaresFourIcon, t('discovery.viewGrid')],
                ['list', ListBulletsIcon, t('discovery.viewList')],
              ] as const
            ).map(([value, Icon, label]) => (
              <button
                key={value}
                type="button"
                role="radio"
                aria-checked={view === value}
                aria-label={label}
                title={label}
                onClick={() => chooseLibraryView(value)}
                className="grid size-8 place-items-center rounded-full text-muted-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring aria-checked:bg-card aria-checked:text-foreground aria-checked:shadow-elev-1"
              >
                <Icon aria-hidden="true" className="size-4" />
              </button>
            ))}
          </div>
        </div>
      </div>
      {publicSearch && !searchPending && (
        <SearchSources params={params} total={loading ? undefined : data?.total} />
      )}
      {error ? (
        <Notice>{error}</Notice>
      ) : !data ? (
        <div className="song-grid" aria-label={t('messages.loadingCharts')}>
          {[0, 1, 2, 3, 4, 5].map((n) => (
            <Skeleton className="aspect-[3/4] rounded-[20px]" key={n} />
          ))}
        </div>
      ) : data?.items.length ? (
        <>
          {view === 'list' ? (
            <div
              data-testid="chart-list"
              className={cn(
                'rounded-[24px] bg-card p-2 shadow-elev-1 transition-opacity',
                loading && 'opacity-60',
              )}
            >
              {data.items.map((chart) => (
                <ChartRow key={chart.id} chart={chart} />
              ))}
            </div>
          ) : (
            <div className={cn('song-grid transition-opacity', loading && 'opacity-60')}>
              {data.items.map((chart) => (
                <SiteChartCard key={chart.id} chart={chart} />
              ))}
            </div>
          )}
          <Pager
            label={t('messages.chartPagination')}
            page={page}
            pages={Math.ceil(data.total / data.pageSize)}
            onPage={(to) => update({ page: String(to) })}
          />
        </>
      ) : (
        <EmptyState
          title={
            filtered
              ? publicSearch
                ? t('messages.noMatchesInSource', { source: t(`shell.${SOURCE}`) })
                : t('messages.noMatchingCharts')
              : mine || owner
                ? t('messages.noPublishedChartsYet')
                : t('messages.noChartsYet')
          }
        >
          {filtered && (
            <Button
              variant="outline"
              size="default"
              onClick={() =>
                // The search and every filter go; the order and whose charts these are stay.
                update({
                  q: '',
                  status: '',
                  ...Object.fromEntries(
                    Object.keys(filters)
                      .filter((key) => key !== 'order')
                      .map((key) => [key, '']),
                  ),
                })
              }
            >
              {t('messages.clearFilters')}
            </Button>
          )}
        </EmptyState>
      )}
    </>
  )
}

export function Auth({ register = false }: { register?: boolean }) {
  const { t } = useTranslation()

  const [params] = useSearchParams()
  const session = useSession()
  const destination = params.get('returnTo') || '/'
  return (
    <div className="mx-auto max-w-lg space-y-4 py-8">
      <PageMeta title={register ? t('meta.register') : t('shell.signIn')} noindex />
      <h1 className="text-2xl font-extrabold sm:text-3xl">
        {register ? t('messages.joinTheRhythm') : t('messages.welcomeBack')}
      </h1>
      <Card
        className="min-w-0 p-5 sm:p-6 gap-4 p-6 [&>p]:text-muted-foreground"
        aria-label={t('messages.accountCenterSignIn')}
      >
        <h2 className="text-base font-extrabold">
          {register
            ? t('messages.createAnAccountInTheAccountCenter')
            : t('messages.signInWithOurtaiko')}
        </h2>
        <p>{t('messages.signInNicknameAndPasswordAreManagedInTheAccountCenterYou')}</p>
        {session.error && <Notice>{session.error}</Notice>}
        <a
          className={buttonVariants({ variant: 'default', size: 'default', className: 'w-full' })}
          href={endpoints.login(destination)}
        >
          {t('messages.goToAccountCenter')}
        </a>
        <a
          className={buttonVariants({ variant: 'outline', size: 'default', className: 'w-full' })}
          href={endpoints.accountRegister}
          target="_blank"
          rel="noopener noreferrer"
        >
          {t('messages.createAnOurtaikoAccount')}
        </a>
        {session.user && (
          <Link className={buttonVariants({ variant: 'outline', size: 'default' })} to="/">
            {t('messages.backToHome')}
          </Link>
        )}
      </Card>
    </div>
  )
}
const detailCardClassName = 'rounded-[28px] bg-card p-6 shadow-elev-1'

/** The uploader's notes on a chart. The song page places it in one of two spots by width. */
function ChartNotes({ description, className }: { description: string; className?: string }) {
  const { t } = useTranslation()
  const heading = useId()
  return (
    <section aria-labelledby={heading} className={cn(detailCardClassName, 'space-y-3', className)}>
      <h2 id={heading} className="text-lg font-extrabold">
        {t('messages.notes')}
      </h2>
      <p className="whitespace-pre-wrap text-sm leading-7 text-muted-foreground wrap-anywhere">
        {description}
      </p>
    </section>
  )
}
// A list of facts, one to a row: the name at the left, what it is at the right.
const rowsClassName =
  '-mt-px grid grid-cols-[auto_minmax(0,1fr)] text-sm [&>dd]:border-t [&>dd]:py-2.5 [&>dd]:text-right [&>dd]:font-semibold [&>dd]:wrap-anywhere [&>dt]:border-t [&>dt]:py-2.5 [&>dt]:pr-4 [&>dt]:text-muted-foreground'
const manageItemClassName =
  'flex min-h-11 w-full items-center justify-between gap-3 text-left text-sm text-foreground transition-colors hover:text-link focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded-md'

type DetailSection = 'info' | 'activity' | 'comments'
type PageTab = 'info' | 'chart' | 'leaderboard' | 'comments'

/** What a chart's page says of it to search engines and link cards. */
function chartMeta(chart: Chart | null, missing: boolean, t: TFunction): PageMetaProps {
  // A chart that is not there is no page to index.
  if (missing) return { title: t('messages.chartNotFound'), noindex: true }
  if (!chart) return { type: 'music.song' }
  const { title } = chartText(chart, i18n.resolvedLanguage)
  const courses = chart.difficulties.map((d) => `${blockName(d)} ★${d.level}`).join(' / ')
  return {
    title,
    description:
      chart.description.trim() ||
      (chart.maker.trim()
        ? t('meta.chartBy', { title, maker: chart.maker.trim(), courses })
        : t('meta.chart', { title, courses })),
    // A link card's picture is an absolute address every reader can load: the canonical one.
    image: canonicalFileUrl(coverSource(chart)) || undefined,
    type: 'music.song',
  }
}

export function Detail() {
  const { t } = useTranslation()
  const { EditMetadata, chartStats, chartRecord } = useSite()
  const { notify } = useNotification()
  const { id, commentId } = useParams(),
    session = useSession(),
    navigate = useNavigate(),
    location = useLocation()
  const [actionError, setError] = useState(''),
    [confirm, setConfirm] = useState(false),
    [leaving, setLeaving] = useState(false),
    [busy, setBusy] = useState(false),
    [packaging, setPackaging] = useState(false)
  const [editing, setEditing] = useState(false)
  // The saved notice hands focus back here; the edit dialog is gone by then.
  const editButton = useRef<HTMLButtonElement>(null)
  const [coverEditing, setCoverEditing] = useState(false)
  const [collaborating, setCollaborating] = useState(false)
  const [collecting, setCollecting] = useState(false)
  // Below lg the page shows one section at a time; wider screens show them all.
  const [section, setSection] = useState<DetailSection>('info')
  const [activityTab, setActivityTab] = useState<ActivityTab>('image')
  // The block the chart area shows (slot key); empty for the default one.
  const [chosenCourse, setChosenCourse] = useState('')
  // The play button beside the cover, counted by press: each opens the player on practice and
  // brings it on screen. Choosing a tab by hand is no such request.
  const [playRequest, setPlayRequest] = useState(0)
  const activity = useRef<HTMLDivElement>(null)
  const [query] = useSearchParams()
  const replayParam = query.get('replay') ?? ''
  // /charts/{id}?by=number|nijiiro|id: links from other sites name a chart by what they know of
  // it. Everything after the read goes by chart.id.
  const by = query.get('by') ?? ''
  const read = chartQueries.detail<Chart>(id ?? '', by)
  const { data: chart = null, error: readError, refetch } = useQuery({ ...read, enabled: !!id })
  // What was read before stays on show when reading it again fails.
  const readProblem = chart ? null : readError
  const setChart = (change: Updater<Chart | undefined, Chart | undefined>) => {
    queryClient.setQueryData(read.queryKey, change)
    void invalidateChartLists()
  }
  const loadedId = chart?.id ?? ''
  // ?replay=<score id>: where a recording was before plays had pages of their own.
  useEffect(() => {
    if (replayParam) navigate(`${scorePage(replayParam)}?play=1`, { replace: true })
  }, [replayParam, navigate])
  // ?board=<block>: the leaderboard of that block, as a play's page links to it.
  const boardParam = query.get('board') ?? ''
  const [boardRequest, setBoardRequest] = useState(0)
  useEffect(() => {
    if (!loadedId || !boardParam) return
    setChosenCourse(boardParam)
    setSection('activity')
    setActivityTab('leaderboard')
    setBoardRequest((n) => n + 1)
  }, [loadedId, boardParam])
  const play = () => {
    setSection('activity')
    setActivityTab('preview')
    setPlayRequest((n) => n + 1)
  }
  const chooseActivityTab = (tab: ActivityTab) => {
    setPlayRequest(0)
    setActivityTab(tab)
  }
  // After the render that put the player's section on show (below lg it was hidden).
  useEffect(() => {
    if (playRequest || boardRequest) activity.current?.scrollIntoView({ block: 'start' })
  }, [playRequest, boardRequest])
  useEffect(() => {
    setError('')
    setEditing(false)
    setCoverEditing(false)
    setCollaborating(false)
    setCollecting(false)
    setConfirm(false)
    setLeaving(false)
    setActivityTab('image')
    setChosenCourse('')
    setPlayRequest(0)
  }, [id, by])
  useEffect(() => {
    setSection(commentId || location.hash === '#comments' ? 'comments' : 'info')
  }, [id, commentId, location.hash])
  // The archive is built here from the stored files; leaving the page cancels it.
  const packageRequest = useRef<AbortController | null>(null)
  useEffect(() => () => packageRequest.current?.abort(), [id])
  const downloadPackage = async () => {
    if (!chart) return
    const controller = new AbortController()
    packageRequest.current = controller
    setPackaging(true)
    try {
      const archive = await buildChartPackage(chart, controller.signal)
      saveBlob(archive, packageFilename(chartText(chart, i18n.resolvedLanguage).title))
    } catch {
      if (!controller.signal.aborted) notify(t('messages.chartPackageDownloadFailed'), 'error')
    } finally {
      if (packageRequest.current === controller) setPackaging(false)
    }
  }
  // Give up one's share of a co-owned chart; the other owners keep it.
  const leave = async () => {
    if (!chart) return
    setBusy(true)
    try {
      await api(endpoints.chartOwnership(chart.id), jsonRequest('DELETE', {}, session.csrfToken))
      setLeaving(false)
      setChart(await api<Chart>(endpoints.chartDetail(chart.id)))
      notify(t('collaboration.left'), 'success')
    } catch (e) {
      setLeaving(false)
      notify((e as Error).message, 'error')
    } finally {
      setBusy(false)
    }
  }
  const remove = async () => {
    if (!chart) return
    setError('')
    setBusy(true)
    try {
      await api(endpoints.chart(chart.id), jsonRequest('DELETE', {}, session.csrfToken))
      setConfirm(false)
      navigate('/me/charts')
      void chartDeleted(chart.id)
      notify(t('messages.chartDeleted'), 'success')
    } catch (e) {
      setConfirm(false)
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  usePageMeta(chartMeta(chart, isMissing(readProblem), t))
  if (!id) return <Notice>{t('messages.missingSongId')}</Notice>
  if (!chart)
    return readProblem ? (
      <ReadProblem
        error={readProblem}
        missing={t('messages.chartNotFound')}
        onRetry={() => void refetch()}
      >
        <Link to="/">{t('messages.backToExplore')}</Link>
      </ReadProblem>
    ) : (
      <p role="status" className="text-sm text-muted-foreground">
        {t('messages.loadingChart')}
      </p>
    )
  if (!supportsChart(chart)) return <Notice>{t('messages.thisChartTypeIsNotSupported')}</Notice>
  const text = chartText(chart, i18n.resolvedLanguage)
  const course = chart.difficulties.some((d) => slotKey(d) === chosenCourse)
    ? chosenCourse
    : defaultDifficulty(chart.difficulties)
  const chosenDifficulty = chart.difficulties.find((d) => slotKey(d) === course)
  const showConstants = hasConstants(chart.difficulties)
  const hasNotes = !!chart.description.trim()
  // The API decides; this only hides controls that would be refused.
  const isOwner = isChartOwner(chart, session.user?.id)
  const canManage = isOwner || !!session.user?.isAdmin
  const hasFiles = chart.hasFiles !== false
  // Only a published chart is played, voted on, commented, listed or tagged: one that is not is
  // its owners' and the managers' alone (chart-status.tsx).
  const onShow = chart.status === 'published'
  // A chart without files has no leaderboard to open.
  const pageTabs: [PageTab, string][] = [
    ['info', t('messages.aboutTab')],
    ['chart', t('messages.chartTab')],
    ...(hasFiles && onShow
      ? [['leaderboard', t('messages.leaderboardTab')] as [PageTab, string]]
      : []),
    ...(onShow ? [['comments', t('interactions.publicCommentCount')] as [PageTab, string]] : []),
  ]
  const date = (value: string) =>
    new Date(value).toLocaleString(formatLocale(i18n.resolvedLanguage), {
      dateStyle: 'medium',
      timeStyle: 'short',
    })
  const pageTab: PageTab =
    section === 'activity' ? (activityTab === 'leaderboard' ? 'leaderboard' : 'chart') : section
  const selectPageTab = (value: PageTab) => {
    if (value === 'info' || value === 'comments') return setSection(value)
    setSection('activity')
    if (value === 'leaderboard') setActivityTab('leaderboard')
    else if (activityTab === 'leaderboard') setActivityTab('image')
  }
  // The difficulties: from lg in the about column, below lg at the head of the chart tab.
  const difficultyCard = (headingId: string, className: string) => (
    <section aria-labelledby={headingId} className={cn(detailCardClassName, className)}>
      <h2 id={headingId} className="pb-2 text-lg font-extrabold">
        {t('messages.chartDifficulty')}
      </h2>
      {/* Choosing one turns the constants, the chart image and the leaderboard to it. */}
      <ul className="-mx-2 space-y-0.5" data-testid="detail-difficulties">
        {chart.difficulties
          .filter((d) => isSupportedCourse(d.course))
          .map((d) => {
            const rated = d.constants?.find((r) => r.route === 'master') ?? d.constants?.[0]
            return (
              <li key={slotKey(d)}>
                <button
                  type="button"
                  aria-pressed={slotKey(d) === course}
                  onClick={() => setChosenCourse(slotKey(d))}
                  className="flex min-h-11 w-full items-center gap-3 rounded-[14px] px-2 py-1 text-left text-sm transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring aria-pressed:bg-secondary aria-pressed:text-secondary-foreground"
                >
                  {/* The emblem names the course, so only a pair's side is written ("1P"); the
                      box reads out the whole block name. */}
                  <LevelBox course={d.course} level={d.level} name={blockName(d)} />
                  <span className="flex min-w-0 flex-1 items-baseline gap-2">
                    {d.side !== 'single' && (
                      <span aria-hidden="true" className="shrink-0 font-medium">
                        {sideName(d.side)}
                      </span>
                    )}
                    {/* Who designed this block's notes: NOTESDESIGNERn, else MAKER. */}
                    {d.maker && (
                      <span className="inline-flex min-w-0 items-center gap-1 self-center text-xs opacity-75">
                        <PencilSimpleLineIcon
                          className="size-3.5 shrink-0"
                          aria-label={t('messages.chartCreator')}
                        />
                        <span className="truncate">{d.maker}</span>
                      </span>
                    )}
                  </span>
                  {d.branching && (
                    <GitBranchIcon
                      className="size-3.5 shrink-0"
                      aria-label={t('messages.hasBranching')}
                    />
                  )}
                  {rated && rated.mainConstant > 0 && (
                    <span className="shrink-0 text-xs tabular-nums opacity-80">
                      {t('constants.main')} {formatConstant(rated.mainConstant)}
                    </span>
                  )}
                </button>
              </li>
            )
          })}
      </ul>
      {hasFiles && onShow && <MyRecord difficulty={chosenDifficulty} />}
    </section>
  )
  return (
    <div className="flex flex-col gap-6">
      <header className="space-y-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <SourceTag source={SOURCE} />
          {chartStats && (
            <dl className="contents [&>div]:inline-flex [&>div]:h-[1.375rem] [&>div]:items-center [&>div]:gap-1.5 [&>div]:rounded-[7px] [&>div]:border [&>div]:px-2 [&>div]:text-xs [&_dd]:font-semibold [&_dd]:tabular-nums [&_dt]:text-muted-foreground">
              {chartStats(chart)}
            </dl>
          )}
          <CategoryLabels ids={chart.categoryIds} />
          {chart.eventId && <EventBadge id={chart.eventId} />}
        </div>
        {onShow && <ChartTags chart={chart} />}
        <h1
          id="chart-title"
          className="text-3xl leading-[1.18] font-extrabold tracking-tight wrap-anywhere sm:text-4xl"
        >
          {text.title}
          <ChartStatusBadge status={chart.status} className="ml-3 align-middle" />
        </h1>
        {text.subtitle && (
          <p className="text-muted-foreground wrap-anywhere sm:text-lg">{text.subtitle}</p>
        )}
        {chart.title !== text.title && (
          <p className="text-sm text-muted-foreground wrap-anywhere">{chart.title}</p>
        )}
      </header>
      <ChartStatusNotice chart={chart} onSaved={(saved) => setChart(saved)} />
      {actionError && <Notice>{actionError}</Notice>}
      {/* Named, so both columns can tell when the right one (all but 24rem and the gap) is 48rem wide. */}
      <div className="@container/detail grid items-start gap-5 lg:grid-cols-[minmax(0,24rem)_minmax(0,1fr)]">
        {/* The cover with what one does with the song: listen, take it, keep it, rate it. */}
        <div className="flex min-w-0 flex-col gap-4 lg:col-start-1 lg:row-start-1">
          {/* Below lg the cover is kept small, so what one does with the song is on screen. */}
          <ChartCover chart={chart} className="max-lg:w-48 sm:max-lg:w-64" />
          {hasFiles ? (
            <ChartAudioPlayer
              compact
              className="rounded-[20px] border-0 bg-card px-4 py-3 shadow-elev-1"
              label={t('messages.audioPreview')}
              chartId={chart.id}
              version={chart.audioHash}
              startAt={chart.demoStart}
              knownDuration={chart.duration}
            />
          ) : (
            <p
              role="status"
              className="flex items-center gap-2 rounded-[20px] bg-muted px-4 py-3 text-sm text-muted-foreground"
            >
              <FileDashedIcon size={18} aria-hidden="true" />
              {t('messages.noFilesText')}
            </p>
          )}
          <div className="flex flex-wrap items-center gap-2">
            {hasFiles ? (
              <>
                {/* Playing it here comes first: it needs nothing installed. */}
                <Button size="lg" className="h-11 flex-1 px-5 sm:flex-none" onClick={play}>
                  <PlayIcon size={18} weight="fill" aria-hidden="true" />
                  {t('messages.playInBrowser')}
                </Button>
                <Button
                  variant="secondary"
                  size="lg"
                  className="h-11 flex-1 px-5 sm:flex-none"
                  disabled={packaging}
                  onClick={downloadPackage}
                >
                  <Download size={18} aria-hidden="true" />
                  {t(packaging ? 'messages.packagingChart' : 'messages.downloadChartPackage')}
                </Button>
              </>
            ) : canManage ? (
              <Link
                className={cn(buttonVariants({ size: 'lg' }), 'h-11 flex-1 px-5 sm:flex-none')}
                to={`/charts/${chart.id}/update`}
              >
                <Upload size={18} aria-hidden="true" />
                {t('messages.uploadChartFiles')}
              </Link>
            ) : null}
            {session.user && onShow && (
              <Button
                variant="secondary"
                size="lg"
                className="h-11"
                aria-label={t('playlists.addToPlaylist')}
                onClick={() => setCollecting(true)}
              >
                <PlaylistIcon size={17} aria-hidden="true" />
                <span className="max-sm:hidden">{t('playlists.addToPlaylist')}</span>
              </Button>
            )}
            {onShow && (
              <>
                <VoteControl
                  size="lg"
                  className="rounded-full bg-muted"
                  upvotes={chart.upvotes}
                  downvotes={chart.downvotes}
                  myVote={chart.myVote}
                  label={t('interactions.voteOnChart')}
                  onVote={(value: Vote) =>
                    api<VoteResult>(
                      endpoints.chartVote(chart.id),
                      jsonRequest('PUT', { value }, session.csrfToken),
                    )
                  }
                  onResult={(result) =>
                    setChart((current) =>
                      current?.id === chart.id ? { ...current, ...result } : current,
                    )
                  }
                />
                <a
                  href="#comments"
                  onClick={() => setSection('comments')}
                  className="inline-flex h-11 items-center gap-1.5 rounded-full px-3 text-sm text-muted-foreground hover:text-foreground max-sm:hidden"
                >
                  <ChatCircleIcon size={18} aria-hidden="true" />
                  {t('interactions.commentCount', { count: chart.commentCount })}
                </a>
              </>
            )}
          </div>
        </div>
        <Tabs
          value={pageTab}
          onValueChange={(value) => selectPageTab(value as PageTab)}
          className="lg:hidden"
        >
          {/* Short labels, each tab as wide as its label needs; one that still does not fit is cut short. */}
          <TabsList
            aria-label={t('messages.chartSections')}
            className="flex h-auto w-full gap-0.5 rounded-[16px] bg-muted p-1"
          >
            {pageTabs.map(([value, label]) => (
              <TabsTrigger
                key={value}
                value={value}
                className="h-9 min-w-0 flex-auto px-1.5 text-sm text-muted-foreground after:hidden"
              >
                <span className="truncate">{label}</span>
                {value === 'comments' && chart.commentCount > 0 && (
                  <span className="text-xs tabular-nums">{chart.commentCount}</span>
                )}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
        <div
          className={cn(
            'flex min-w-0 flex-col gap-5 lg:col-start-2 lg:row-start-1',
            (hasNotes || canManage) && 'lg:row-span-2',
            section !== 'info' && 'max-lg:hidden',
          )}
        >
          {/* What a player came for is first: the difficulties beside the constants of the one
              chosen, then the chart's facts beside its notes. A card without its pair takes the
              full row. On narrower desktops the notes move under the cover; on phones the
              difficulties and constants head the chart tab and the notes follow the facts. */}
          <div className="grid gap-5 @min-[73.25rem]/detail:grid-cols-2">
            {difficultyCard(
              'chart-difficulties-heading',
              cn('max-lg:hidden', !showConstants && '@min-[73.25rem]/detail:col-span-2'),
            )}
            {showConstants && (
              <DifficultyConstants
                key={course}
                difficulty={chosenDifficulty}
                className="max-lg:hidden"
              />
            )}
            <section
              aria-labelledby="chart-information-heading"
              className={cn(detailCardClassName, !hasNotes && '@min-[73.25rem]/detail:col-span-2')}
            >
              <h2 id="chart-information-heading" className="pb-2 text-lg font-extrabold">
                {t('messages.chartInformation')}
              </h2>
              <div className="overflow-hidden">
                <dl className={rowsClassName}>
                  <dt>{t('messages.chartNumber')}</dt>
                  <dd className="tabular-nums">{chart.numberId}</dd>
                  <dt>BPM</dt>
                  <dd className="tabular-nums">{formatBpm(chart.bpm) ?? '—'}</dd>
                  <dt>{t('messages.duration')}</dt>
                  <dd className="tabular-nums">
                    {hasFiles ? formatDuration(chart.duration) : '—'}
                  </dd>
                  {chart.scenePreset && (
                    <>
                      <dt>{t('messages.scenePreset')}</dt>
                      <dd className="wrap-anywhere">{chart.scenePreset}</dd>
                    </>
                  )}
                  {chartOwners(chart).length > 0 && (
                    <>
                      {/* Centred inside, so its rule still runs along the top of the row. */}
                      <dt className="flex items-center">{t('collaboration.owners')}</dt>
                      <dd className="flex flex-wrap justify-end gap-3">
                        {chartOwners(chart).map((owner) => (
                          <PlayerLink
                            key={owner.id}
                            className="inline-flex max-w-full items-center gap-2 align-middle text-link hover:underline"
                            id={owner.id}
                          >
                            <UserAvatar
                              nickname={owner.nickname}
                              avatarPath={owner.avatarPath}
                              className="size-6"
                              fallbackClassName="text-xs"
                            />
                            <span className="min-w-0 wrap-anywhere">{owner.nickname}</span>
                          </PlayerLink>
                        ))}
                      </dd>
                    </>
                  )}
                  {chartRecord?.(chart)}
                  <dt>{t('messages.createdAt')}</dt>
                  <dd>
                    <time dateTime={chart.createdAt}>{date(chart.createdAt)}</time>
                  </dd>
                  <dt>{t('messages.lastChanged')}</dt>
                  <dd>
                    <time dateTime={chart.updateAt}>{date(chart.updateAt)}</time>
                  </dd>
                </dl>
                <ChartVersions id={chart.id} />
              </div>
            </section>
            {hasNotes && (
              <ChartNotes
                description={chart.description}
                className="hidden max-lg:block @min-[73.25rem]/detail:block"
              />
            )}
          </div>
        </div>
        {/* From lg these go under the cover, where the other column leaves room. */}
        <div
          className={cn(
            'flex min-w-0 flex-col gap-5 empty:hidden lg:col-start-1 lg:row-start-2',
            !canManage && 'max-lg:hidden @min-[73.25rem]/detail:hidden',
            section !== 'info' && 'max-lg:hidden',
          )}
        >
          {hasNotes && (
            <ChartNotes
              description={chart.description}
              className="max-lg:hidden @min-[73.25rem]/detail:hidden"
            />
          )}
          {canManage && (
            <section
              aria-labelledby="chart-manage-heading"
              className={cn(detailCardClassName, 'space-y-1')}
            >
              <h2 id="chart-manage-heading" className="pb-2 text-lg font-extrabold">
                {t('messages.manageChart')}
              </h2>
              <ul className="divide-y">
                <li>
                  <Link className={manageItemClassName} to={`/charts/${chart.id}/update`}>
                    {hasFiles ? t('messages.updateSongAndCharts') : t('messages.uploadChartFiles')}
                    <CaretRightIcon
                      className="size-4 shrink-0 text-muted-foreground"
                      aria-hidden="true"
                    />
                  </Link>
                </li>
                {hasFiles && (
                  <li>
                    <Link className={manageItemClassName} to={`/charts/${chart.id}/edit`}>
                      {t('editor.open')}
                      <CaretRightIcon
                        className="size-4 shrink-0 text-muted-foreground"
                        aria-hidden="true"
                      />
                    </Link>
                  </li>
                )}
                <li>
                  <button
                    ref={editButton}
                    type="button"
                    className={manageItemClassName}
                    onClick={() => setEditing(true)}
                  >
                    {t('messages.editInformation')}
                    <CaretRightIcon
                      className="size-4 shrink-0 text-muted-foreground"
                      aria-hidden="true"
                    />
                  </button>
                </li>
                {canManage && (
                  <li>
                    <button
                      type="button"
                      className={manageItemClassName}
                      onClick={() => setCoverEditing(true)}
                    >
                      {coverSource(chart) ? t('messages.changeCover') : t('messages.addCover')}
                      <CaretRightIcon
                        className="size-4 shrink-0 text-muted-foreground"
                        aria-hidden="true"
                      />
                    </button>
                  </li>
                )}
                {isOwner && (
                  <li>
                    <button
                      type="button"
                      className={manageItemClassName}
                      onClick={() => setCollaborating(true)}
                    >
                      {t('collaboration.add')}
                      <CaretRightIcon
                        className="size-4 shrink-0 text-muted-foreground"
                        aria-hidden="true"
                      />
                    </button>
                  </li>
                )}
                {isOwner && chartOwners(chart).length > 1 && (
                  <li>
                    <button
                      type="button"
                      className={manageItemClassName}
                      onClick={() => setLeaving(true)}
                    >
                      {t('collaboration.leave')}
                    </button>
                  </li>
                )}
                <ChartStatusActions
                  chart={chart}
                  onSaved={(saved) => setChart(saved)}
                  className={manageItemClassName}
                />
                {canManage && (
                  <li>
                    <button
                      type="button"
                      className={cn(manageItemClassName, 'text-destructive hover:text-destructive')}
                      onClick={() => setConfirm(true)}
                    >
                      {t('messages.deleteChart')}
                    </button>
                  </li>
                )}
              </ul>
              {leaving && (
                <Modal
                  title={t('collaboration.leaveTitle')}
                  busy={busy}
                  onDismiss={() => setLeaving(false)}
                  actions={
                    <>
                      <DialogClose
                        render={<Button type="button" variant="outline" size="default" />}
                        disabled={busy}
                      >
                        {t('messages.cancel')}
                      </DialogClose>
                      <Button
                        type="button"
                        variant="destructive"
                        size="default"
                        disabled={busy}
                        onClick={leave}
                      >
                        {busy ? t('collaboration.leavingNow') : t('collaboration.leaveConfirm')}
                      </Button>
                    </>
                  }
                >
                  {t('collaboration.leaveDescription')}
                </Modal>
              )}
              {confirm && (
                <Modal
                  title={t('messages.deleteThisChart')}
                  busy={busy}
                  onDismiss={() => setConfirm(false)}
                  actions={
                    <>
                      <DialogClose
                        render={<Button type="button" variant="outline" size="default" />}
                        disabled={busy}
                      >
                        {t('messages.cancel')}
                      </DialogClose>
                      <Button
                        type="button"
                        variant="destructive"
                        size="default"
                        disabled={busy}
                        onClick={remove}
                      >
                        {busy ? t('messages.deleting') : t('messages.confirmDeletion')}
                      </Button>
                    </>
                  }
                >
                  {t('messages.deleteChartText')}
                </Modal>
              )}
            </section>
          )}
        </div>
      </div>
      <div className={cn('flex min-w-0 flex-col gap-5', section !== 'activity' && 'max-lg:hidden')}>
        {/* Below lg the difficulties and their constants head the chart tab (not the leaderboard);
            from lg they are in the other column. */}
        {activityTab !== 'leaderboard' &&
          difficultyCard('chart-difficulties-heading-chart', 'lg:hidden')}
        {showConstants && (
          <DifficultyConstants key={course} difficulty={chosenDifficulty} className="lg:hidden" />
        )}
        {hasFiles ? (
          // Clear of the top bar when the play button brings it on screen.
          <div ref={activity} className="min-w-0 scroll-mt-24">
            <ChartActivity
              key={`${chart.id}:${chart.difficulties.map((d) => d.chartHash ?? '').join(',')}:${chart.audioHash}`}
              chart={chart}
              tab={activityTab}
              onTabChange={chooseActivityTab}
              course={course}
              onCourseChange={setChosenCourse}
              playRequest={playRequest}
              leaderboard={onShow}
            />
          </div>
        ) : (
          <section
            className={cn(
              detailCardClassName,
              'flex flex-col items-center gap-3 py-12 text-center',
            )}
            aria-label={t('messages.chartImage')}
          >
            <FileDashedIcon size={32} className="text-muted-foreground" aria-hidden="true" />
            <h2 className="text-lg font-extrabold">{t('messages.noFiles')}</h2>
            <p className="max-w-md text-sm text-muted-foreground">
              {canManage ? t('messages.noFilesManagerText') : t('messages.noFilesText')}
            </p>
            {canManage && (
              <Link
                className={buttonVariants({ variant: 'outline' })}
                to={`/charts/${chart.id}/update`}
              >
                <Upload size={16} aria-hidden="true" />
                {t('messages.uploadChartFiles')}
              </Link>
            )}
          </section>
        )}
      </div>
      <div className={cn('min-w-0', (section !== 'comments' || !onShow) && 'max-lg:hidden')}>
        {onShow && (
          <CommentSection
            subject={chartSubject(chart)}
            focusId={commentId}
            onCountChange={(delta) =>
              setChart((current) =>
                current?.id === chart.id
                  ? { ...current, commentCount: Math.max(0, current.commentCount + delta) }
                  : current,
              )
            }
          />
        )}
      </div>
      <SimilarCharts
        key={`${chart.id}:${course}`}
        chart={chart}
        difficulty={chosenDifficulty}
        className={cn(section !== 'info' && 'max-lg:hidden')}
      />
      {editing && canManage && (
        <EditMetadata
          key={chart.id}
          chart={chart}
          csrf={session.csrfToken}
          onDismiss={() => setEditing(false)}
          onSaved={(updated) => {
            setChart(updated as Chart)
            setEditing(false)
            notify(t('messages.chartInformationSaved'), 'success', '', editButton)
          }}
        />
      )}
      {collecting && session.user && (
        <AddToPlaylistDialog chart={chart} onDismiss={() => setCollecting(false)} />
      )}
      {collaborating && isOwner && (
        <CollaborationDialog chart={chart} onDismiss={() => setCollaborating(false)} />
      )}
      {coverEditing && canManage && (
        <CoverDialog
          chart={chart}
          onDismiss={() => setCoverEditing(false)}
          onSaved={({ coverHash, songCoverPath }) =>
            setChart((current) =>
              current?.id === chart.id ? { ...current, coverHash, songCoverPath } : current,
            )
          }
        />
      )}
    </div>
  )
}

// My charts and the publish form on one page: /me/charts lists the user's
// charts, /me/charts/publish publishes a new one.
export function ChartManagerPage() {
  const { t } = useTranslation()
  const { UploadPage } = useSite()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const tab = pathname.replace(/\/$/, '').endsWith('/publish') ? 'publish' : 'charts'
  return (
    <>
      <PageMeta title={t('messages.chartManager')} noindex />
      <div className="space-y-1.5">
        <h1 className="text-4xl leading-[1.1] font-extrabold tracking-tight sm:text-5xl">
          {t('messages.chartManager')}
        </h1>
      </div>
      <Tabs
        value={tab}
        onValueChange={(value) =>
          navigate(value === 'publish' ? '/me/charts/publish' : '/me/charts')
        }
      >
        <TabsList aria-label={t('messages.chartManager')}>
          <TabsTrigger value="charts">{t('messages.myCharts')}</TabsTrigger>
          <TabsTrigger value="publish">
            <Upload aria-hidden="true" />
            {t('messages.publishChart')}
          </TabsTrigger>
        </TabsList>
      </Tabs>
      {tab === 'publish' ? <UploadPage embedded /> : <Library mine embedded />}
    </>
  )
}
