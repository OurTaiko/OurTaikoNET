// The pages both sites share: the chart list, sign-in, a chart's page and the chart manager.
// What a site still has its own of comes from its Site (site.tsx).
import { ChartManage, canManageChart, type ManagedChart } from './chart-manage'
import { ChartStatusNotice, myChartStatuses, type MyChartStatus } from './chart-status'
import { AddToPlaylistDialog } from './playlist-dialogs'
import { i18n } from './i18n'
import { chartText } from './chart-language'
import { buildChartPackage, packageFilename, saveBlob } from './chart-package'
import { useTranslation } from 'react-i18next'
import { endpoints } from './api/endpoints'
import { ChartHeader, ChartInformation, ChartNotes } from './components/chart-overview'
import { ChartDifficulties, DifficultyShortcuts } from './components/chart-difficulties'
import { buttonVariants, Button } from './components/ui/button'
import { ChartRow } from './components/chart-row'
import { LibraryChannels } from './components/library-channels'
import { RandomChart } from './components/random-chart'
import { SearchSources } from './components/search-sources'
import { SimilarCharts } from './components/similar-charts'
import { readChartFilters } from './chart-filters'
import { chooseLibraryView, useLibraryView } from './library-view'
import { Skeleton } from './components/ui/skeleton'
import { Card } from './components/ui/card'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQuery, type Updater } from '@tanstack/react-query'
import { queryClient } from './query/client'
import { chartQueries, invalidateChartLists } from './queries/charts'
import {
  DownloadSimpleIcon as Download,
  UploadSimpleIcon as Upload,
  ChatCircleIcon,
  ListBulletsIcon,
  SquaresFourIcon,
  PlaylistIcon,
  PlayIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from './api/client'
import type { Vote, VoteResult } from './api/types'
import { SiteChartCard } from './components/chart-card'
import { blockName, groupCourses, slotKey, supportsChart } from './courses'
import { defaultDifficulty, hasConstants } from './chart-difficulty'
import { DifficultyConstants } from './difficulty-constants'
import { useSession } from './session'
import { useSite } from './site'
import { scorePage } from './score-page'
import { ChartActivity } from './chart-activity'
import type { ActivityTab } from './chart-activity'
import { Notice } from './notifications'
import { useNotification } from './notification-context'
import { CommentSection, chartSubject } from './comments'
import { VoteControl } from './components/vote-control'
import { Tabs, TabsList, TabsTrigger } from './components/ui/tabs'
import { cn } from './lib/utils'
import { coverSource } from './cover'
import { PageHero } from './components/page-hero'
import { Pager } from './components/pager'
import { SOURCE } from './source'
import { EmptyState } from './components/empty-state'
import { ReadProblem } from './components/page-problem'
import { isMissing } from './api/missing'
import { PageMeta, usePageMeta, type PageMetaProps } from './head'
import { canonicalFileUrl } from './distribution'
import type { TFunction } from 'i18next'

// A chart registered without its files yet (OurTaiko Database) has hasFiles false.
type Chart = ManagedChart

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

type DetailSection = 'info' | 'activity' | 'comments'
type PageTab = 'info' | 'chart' | 'leaderboard' | 'comments'

const chartActionClassName =
  'h-auto min-h-11 min-w-0 flex-auto shrink px-2 py-1 text-sm leading-snug text-balance whitespace-normal sm:flex-none sm:px-4 sm:text-base'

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
  const { notify } = useNotification()
  const { id, commentId } = useParams(),
    session = useSession(),
    navigate = useNavigate(),
    location = useLocation()
  const [packaging, setPackaging] = useState(false)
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
  const chosenButton = useRef<HTMLButtonElement>(null)
  const fromShortcut = useRef(false)
  // A phone shortcut is removed when it opens the chart. Continue at its selected block.
  useEffect(() => {
    if (!fromShortcut.current || section !== 'activity') return
    fromShortcut.current = false
    chosenButton.current?.focus({ preventScroll: true })
    chosenButton.current?.scrollIntoView({ block: 'start' })
  }, [section])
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
  const [boardRequest, setBoardRequest] = useState(0)
  // Reset before applying a deep link. A cached chart is available on the very first render.
  useEffect(() => {
    setCollecting(false)
    setActivityTab('image')
    setChosenCourse('')
    setPlayRequest(0)
    setBoardRequest(0)
  }, [id, by])
  const openComments =
    chart?.status === 'published' && (!!commentId || location.hash === '#comments')
  useEffect(() => {
    setSection(openComments ? 'comments' : 'info')
  }, [id, by, openComments])
  // ?board=<block>: the leaderboard of that block, as a play's page links to it.
  const boardParam =
    !openComments && chart?.hasFiles !== false && chart?.status === 'published'
      ? query.get('board')
      : null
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
  const course = chart.difficulties.some((d) => slotKey(d) === chosenCourse)
    ? chosenCourse
    : defaultDifficulty(chart.difficulties)
  const chosenDifficulty = chart.difficulties.find((d) => slotKey(d) === course)
  const groups = groupCourses(chart.difficulties)
  const showConstants = hasConstants(chart.difficulties)
  const hasNotes = !!chart.description.trim()
  // With just one or two rows the facts fit under the selector, beside the radar.
  const shortList = showConstants && groups.length <= 2
  const pairFacts = !!chosenDifficulty && (!showConstants || shortList)
  // The API decides; this only hides controls that would be refused.
  const canManage = canManageChart(chart, session.user)
  const hasFiles = chart.hasFiles !== false
  // Only a published chart is played, voted on, commented, listed or tagged: one that is not is
  // its owners' and the managers' alone (chart-status.tsx).
  const onShow = chart.status === 'published'
  // A registered song without files has neither a chart nor a leaderboard to open.
  const pageTabs: [PageTab, string][] = [['info', t('messages.aboutTab')]]
  if (hasFiles) pageTabs.push(['chart', t('messages.chartTab')])
  if (hasFiles && onShow) pageTabs.push(['leaderboard', t('messages.leaderboard')])
  if (onShow) pageTabs.push(['comments', t('interactions.publicCommentCount')])
  const pageTab: PageTab =
    section === 'activity' ? (activityTab === 'leaderboard' ? 'leaderboard' : 'chart') : section
  const selectPageTab = (value: PageTab) => {
    if (value === 'info' || value === 'comments') return setSection(value)
    setSection('activity')
    if (value === 'leaderboard') setActivityTab('leaderboard')
    else if (activityTab === 'leaderboard') setActivityTab('image')
  }
  return (
    <div className="@container/detail flex min-w-0 flex-col gap-4 sm:gap-5">
      <ChartHeader chart={chart} canManage={canManage}>
        <div className="flex min-w-0 items-stretch gap-2 empty:hidden max-sm:w-full">
          {hasFiles ? (
            <>
              {/* Playing it here comes first: it needs nothing installed. */}
              <Button size="lg" className={chartActionClassName} onClick={play}>
                <PlayIcon size={18} weight="fill" aria-hidden="true" />
                {t('messages.playInBrowser')}
              </Button>
              <Button
                variant="secondary"
                size="lg"
                className={chartActionClassName}
                disabled={packaging}
                onClick={downloadPackage}
              >
                <Download size={18} aria-hidden="true" />
                {t(packaging ? 'messages.packagingChart' : 'messages.downloadChartPackage')}
              </Button>
            </>
          ) : canManage ? (
            <Link
              className={cn(buttonVariants({ size: 'lg' }), chartActionClassName)}
              to={`/charts/${chart.id}/update`}
            >
              <Upload size={18} aria-hidden="true" />
              {t('messages.uploadChartFiles')}
            </Link>
          ) : null}
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-1.5 empty:hidden max-sm:w-full">
          {session.user && onShow && (
            <Button
              variant="secondary"
              size="lg"
              className="h-11 px-3 text-sm"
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
                className="inline-flex h-11 items-center gap-1.5 rounded-full px-2 text-sm text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring max-sm:ml-auto"
              >
                <ChatCircleIcon size={18} aria-hidden="true" />
                {t('interactions.commentCount', { count: chart.commentCount })}
              </a>
            </>
          )}
          {/* Last, so that the buttons everyone has stay where they are for those who manage. */}
          <ChartManage key={chart.id} chart={chart} setChart={setChart} className="size-11" />
        </div>
      </ChartHeader>
      <ChartStatusNotice chart={chart} onSaved={(saved) => setChart(saved)} />
      <Tabs
        value={pageTab}
        onValueChange={(value) => selectPageTab(value as PageTab)}
        className={pageTabs.length > 1 ? 'lg:hidden' : 'hidden'}
      >
        <TabsList
          aria-label={t('messages.chartSections')}
          className="flex h-auto w-full gap-0.5 rounded-[16px] bg-muted p-1"
        >
          {pageTabs.map(([value, label]) => (
            <TabsTrigger
              key={value}
              value={value}
              className="h-9 min-w-0 flex-auto gap-1 px-1 text-xs text-muted-foreground after:hidden min-[360px]:text-sm"
            >
              <span className="truncate">{label}</span>
              {value === 'comments' && chart.commentCount > 0 && (
                <span className="text-xs tabular-nums">{chart.commentCount}</span>
              )}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>
      {chosenDifficulty && pageTab === 'info' && (
        <DifficultyShortcuts
          groups={groups}
          chosen={chosenDifficulty}
          onChoose={(key) => {
            fromShortcut.current = true
            setChosenCourse(key)
            setSection('activity')
            chooseActivityTab('image')
          }}
        />
      )}
      {/* Desktop keeps the cards together. Below lg each card belongs to one tab.
          The leaderboard has its own difficulty switch. */}
      <div
        className={cn(
          'grid min-w-0 gap-4 sm:gap-5 @min-[43rem]/detail:grid-cols-[minmax(15.5rem,34%)_minmax(0,1fr)]',
          pairFacts && 'has-[details[open]]:items-start',
          pageTab !== 'info' && pageTab !== 'chart' && 'max-lg:hidden',
        )}
      >
        {chosenDifficulty && (
          <ChartDifficulties
            groups={groups}
            selectedRef={chosenButton}
            onChoose={setChosenCourse}
            chosen={chosenDifficulty}
            rated={showConstants}
            showRecord={hasFiles && onShow}
            className={cn(
              pageTab !== 'chart' && 'max-lg:hidden',
              !showConstants && 'max-lg:col-span-full',
            )}
          />
        )}
        {showConstants && (
          <DifficultyConstants
            key={course}
            difficulty={chosenDifficulty}
            className={cn(pageTab !== 'chart' && 'max-lg:hidden', shortList && 'lg:row-span-2')}
          />
        )}
        <ChartInformation
          chart={chart}
          className={cn(
            pageTab !== 'info' && 'max-lg:hidden',
            pairFacts ? 'max-lg:col-span-full' : hasNotes ? 'peer self-start' : 'col-span-full',
          )}
        />
        {hasNotes && (
          <ChartNotes
            description={chart.description}
            className={cn(
              'peer-has-[details[open]]:self-start',
              pageTab !== 'info' && 'max-lg:hidden',
              pairFacts && 'col-span-full',
            )}
          />
        )}
      </div>
      {hasFiles && (
        <div
          ref={activity}
          className={cn('min-w-0 scroll-mt-24', section !== 'activity' && 'max-lg:hidden')}
        >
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
      )}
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
      {collecting && session.user && (
        <AddToPlaylistDialog chart={chart} onDismiss={() => setCollecting(false)} />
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
