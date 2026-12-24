import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { CaretLeftIcon, CaretRightIcon, PlayIcon } from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type {
  Course,
  Nameplate as Plate,
  PublicProfile,
  ScoreSort,
  ScoreView,
} from '@players/api/types'
import { Nameplate, TitleBand } from '@players/components/nameplate'
import { VisibilityMark } from '@players/components/title-form'
import { Crown, TwoPlayerMark } from '@sitekit/components/score-marks'
import { ChoiceSelect } from '@players/components/choice-select'
import { LevelBox } from '@sitekit/components/difficulty-badges'
import { UserAvatar } from '@sitekit/components/user-avatar'
import { PresenceLine, WithPresence } from '@sitekit/components/presence'
import { Badge } from '@sitekit/components/ui/badge'
import { Button } from '@sitekit/components/ui/button'
import { MessageButton } from '@sitekit/chat-center'
import { FollowButton } from '@players/components/follow-button'
import { Card, CardContent, CardHeader, CardTitle } from '@sitekit/components/ui/card'
import { Checkbox } from '@sitekit/components/ui/checkbox'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@sitekit/components/ui/tabs'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@sitekit/components/ui/table'
import { Notice } from '@players/notice'
import { playerQueries, type Together } from '@players/queries'
import { useSession } from '@players/session'
import { myTitlesPage } from './titles'
import { danName, offeredDans, titleName, verdictKey } from '@players/dan'
import { DanEmblem } from '@sitekit/components/nameplate-art'
import { formatLocale } from '@players/i18n'
import { ChartsTab, CommentsTab, PlaylistsTab, PlayerStats, Seen } from '@players/pages/user-works'
import { OverviewTab } from '@players/pages/user-overview'
import { cn } from '@sitekit/lib/utils'
import { usePageMeta } from '@sitekit/head'
import { queryClient } from '@sitekit/query/client'
import { canonicalFileUrl } from '@sitekit/distribution'
import { chartText } from '@sitekit/chart-language'

// The Don tab draws with three.js: loaded when it is opened, not with every page.
const DonTab = lazy(() => import('@players/pages/user-don').then((m) => ({ default: m.DonTab })))

const tabs = [
  'overview',
  'don',
  'scores',
  'charts',
  'playlists',
  'dans',
  'titles',
  'comments',
] as const

export function UserPage() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const session = useSession()
  const [params, setParams] = useSearchParams()
  const tab = tabs.find((name) => name === params.get('tab')) ?? 'overview'
  const open = (name: string) =>
    setParams(name === 'overview' ? {} : { tab: name }, { replace: true })
  const read = useQuery(playerQueries.profile(id))
  const profile = read.data
  // What was read before stays on show when reading it again fails.
  const error = profile ? '' : (read.error?.message ?? '')
  const mine = session.user?.id === id
  const nickname = profile?.user.nickname
  usePageMeta({
    title: nickname || undefined,
    description: nickname ? t('meta.player', { name: nickname }) : undefined,
    // A link card's picture is an absolute address every reader can load: the canonical one.
    image: canonicalFileUrl(profile?.user.avatarPath) || undefined,
    type: 'profile',
  })
  if (error) return <Notice>{error}</Notice>
  if (!profile) return <Skeleton className="h-40 w-full rounded-3xl" />
  const plate = {
    ...profile.nameplate,
    nickname: profile.user.nickname,
    avatarPath: profile.user.avatarPath,
  }
  return (
    <div className="space-y-6">
      <Card className="rounded-3xl">
        <CardContent className="flex flex-col gap-6 sm:flex-row sm:items-center">
          <WithPresence userId={id}>
            <UserAvatar
              nickname={profile.user.nickname || '?'}
              avatarPath={profile.user.avatarPath}
              className="size-20"
              fallbackClassName="text-2xl"
            />
          </WithPresence>
          <div className="min-w-0 flex-1 space-y-3">
            <Nameplate plate={plate} />
            <PresenceLine userId={id} />
            <Seen totals={profile.user} />
            {!profile.profilesAvailable && (
              <Notice kind="info">{t('profile.accountCenterDown')}</Notice>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <FollowButton userId={id} follows={profile.follows} />
            <MessageButton userId={id} />
          </div>
        </CardContent>
      </Card>
      {profile.totalsAvailable && <PlayerStats totals={profile.user} />}
      {/* Another player starts afresh: their tabs show nothing of the one before. */}
      <Tabs key={id} value={tab} onValueChange={(value) => open(String(value))} className="gap-5">
        {/* Eight tabs are wider than a phone: the row scrolls sideways there. */}
        <div className="-m-1 p-1 max-w-full overflow-x-auto">
          <TabsList aria-label={t('profile.sections')}>
            <TabsTrigger value="overview">{t('profile.tabs.overview')}</TabsTrigger>
            <TabsTrigger value="don">{t('profile.tabs.don')}</TabsTrigger>
            <TabsTrigger value="scores">{t('profile.tabs.scores')}</TabsTrigger>
            <TabsTrigger value="charts">
              {t('profile.tabs.charts')}
              <TabCount value={profile.user.chartCount} />
            </TabsTrigger>
            <TabsTrigger value="playlists">
              {t('profile.tabs.playlists')}
              <TabCount value={profile.user.playlistCount} />
            </TabsTrigger>
            <TabsTrigger value="dans">{t('profile.tabs.dans')}</TabsTrigger>
            <TabsTrigger value="titles">{t('profile.tabs.titles')}</TabsTrigger>
            <TabsTrigger value="comments">
              {t('profile.tabs.comments')}
              <TabCount value={profile.user.commentCount} />
            </TabsTrigger>
          </TabsList>
        </div>
        <TabsContent value="overview">
          <OverviewTab id={id} plate={plate} onOpen={open} />
        </TabsContent>
        <TabsContent value="don">
          <Suspense fallback={<Skeleton className="h-[480px] w-full rounded-3xl" />}>
            <DonTab id={id} mine={mine} />
          </Suspense>
        </TabsContent>
        <TabsContent value="scores">
          <ScoresTab id={id} profile={profile} />
        </TabsContent>
        <TabsContent value="titles">
          <TitlesTab
            id={id}
            mine={mine}
            plate={plate}
            onPlate={(next) =>
              queryClient.setQueryData(
                playerQueries.profile(id).queryKey,
                (current) => current && { ...current, nameplate: next },
              )
            }
          />
        </TabsContent>
        <TabsContent value="dans">
          <DansTab id={id} />
        </TabsContent>
        <TabsContent value="charts">
          <ChartsTab id={id} />
        </TabsContent>
        <TabsContent value="playlists">
          <PlaylistsTab id={id} />
        </TabsContent>
        <TabsContent value="comments">
          <CommentsTab id={id} />
        </TabsContent>
      </Tabs>
    </div>
  )
}

/** How many of something a tab holds, over both sources; nothing while it is none. */
function TabCount({ value }: { value: number }) {
  return value > 0 ? <span className="tabular-nums opacity-70">{value}</span> : null
}

const courses: Course[] = ['Easy', 'Normal', 'Hard', 'Oni', 'Edit']

export function ScoresTab({ id, profile }: { id: string; profile: PublicProfile }) {
  const { t, i18n } = useTranslation()
  const [view, setView] = useState<ScoreView>('best')
  const [sort, setSort] = useState<ScoreSort>('level')
  const [source, setSource] = useState('all')
  const [course, setCourse] = useState('')
  const [together, setTogether] = useState<Together>('all')
  const [page, setPage] = useState(1)
  const scores = useQuery(
    playerQueries.scores(id, {
      view,
      sort,
      source,
      course,
      together,
      page,
    }),
  )
  const result = scores.data
  // What was read before stays on show when reading it again fails.
  const error = result ? '' : (scores.error?.message ?? '')
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const date = new Intl.DateTimeFormat(formatLocale(language), {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
  const sourceName = (sourceId: string) =>
    profile.sources.find((s) => s.id === sourceId)?.name ?? sourceId
  const pages = result ? Math.max(1, Math.ceil(result.total / result.pageSize)) : 1
  return (
    <Card className="rounded-3xl">
      <CardHeader className="gap-4">
        <div className="flex flex-wrap items-center gap-3">
          <Tabs
            value={view}
            onValueChange={(value) => {
              const next = value as ScoreView
              setView(next)
              setSort(next === 'best' ? 'level' : 'recent')
              setPage(1)
            }}
          >
            <TabsList aria-label={t('scores.view')}>
              <TabsTrigger value="best">{t('scores.best')}</TabsTrigger>
              <TabsTrigger value="all">{t('scores.all')}</TabsTrigger>
            </TabsList>
          </Tabs>
          <ChoiceSelect
            label={t('scores.source')}
            value={source}
            onValueChange={(value) => {
              setSource(value)
              setPage(1)
            }}
            items={[
              { value: 'all', label: t('scores.allSources') },
              ...profile.sources.map((s) => ({ value: s.id, label: s.name })),
            ]}
          />
          <ChoiceSelect
            label={t('scores.course')}
            value={course || 'all'}
            onValueChange={(value) => {
              setCourse(value === 'all' ? '' : value)
              setPage(1)
            }}
            items={[
              { value: 'all', label: t('scores.allCourses') },
              ...courses.map((c) => ({ value: c, label: t(`courses.${c}`) })),
            ]}
          />
          <ChoiceSelect
            label={t('scores.together')}
            value={together}
            onValueChange={(value) => {
              setTogether(value as Together)
              setPage(1)
            }}
            items={[
              { value: 'all', label: t('scores.soloAndTwo') },
              { value: 'solo', label: t('scores.solo') },
              { value: 'two', label: t('plays.twoPlayer') },
            ]}
          />
          <ChoiceSelect
            label={t('scores.sort')}
            value={sort}
            onValueChange={(value) => {
              setSort(value as ScoreSort)
              setPage(1)
            }}
            items={(['level', 'score', 'recent'] as const).map((s) => ({
              value: s,
              label: t(`scores.sorts.${s}`),
            }))}
          />
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {error && <Notice>{error}</Notice>}
        {result?.sources
          .filter((s) => s.error || s.truncated)
          .map((s) => (
            <Notice key={s.id} kind={s.error ? 'error' : 'info'}>
              {s.error
                ? t('scores.sourceDown', { name: s.name })
                : t('scores.truncated', { name: s.name })}
            </Notice>
          ))}
        {!result ? (
          <Skeleton className="h-64 w-full" />
        ) : result.items.length === 0 ? (
          <p className="py-10 text-center text-muted-foreground">{t('scores.empty')}</p>
        ) : (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('scores.song')}</TableHead>
                  <TableHead>{t('scores.course')}</TableHead>
                  <TableHead className="text-right">{t('scores.score')}</TableHead>
                  <TableHead className="text-center">{t('scores.crown.title')}</TableHead>
                  <TableHead className="text-right">{t('scores.judgements')}</TableHead>
                  <TableHead className="text-right">{t('scores.maxCombo')}</TableHead>
                  {view === 'best' && (
                    <TableHead className="text-right">{t('scores.plays')}</TableHead>
                  )}
                  <TableHead>{t('scores.playedAt')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {result.items.map((row) => (
                  <TableRow key={row.source + row.id}>
                    <TableCell className="max-w-72">
                      <div className="flex min-w-0 items-center gap-2">
                        {/* The play's own page: its judgements, its place, its recording. */}
                        <a href={row.scoreUrl} className="truncate font-medium hover:underline">
                          {chartText(row, i18n.resolvedLanguage).title}
                        </a>
                      </div>
                      <div className="mt-1 flex flex-wrap gap-1">
                        <Badge variant="outline">{sourceName(row.source)}</Badge>
                        <TwoPlayerMark play={row} />
                        {!row.isLatest && (
                          <Badge variant="secondary">{t('scores.oldVersion')}</Badge>
                        )}
                        {/* A recording fits only the files it was played on. */}
                        {row.hasReplay && row.isLatest && (
                          <a
                            href={`${row.scoreUrl}?play=1`}
                            className="inline-flex items-center gap-1 rounded-md border px-1.5 text-xs font-medium hover:bg-muted"
                          >
                            <PlayIcon className="size-3" aria-hidden="true" />
                            {t('scores.replay')}
                          </a>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className="whitespace-nowrap">
                      <span className="inline-flex items-center gap-2">
                        {/* The course is written beside the box, so the box reads only the level. */}
                        <LevelBox course={row.course} level={row.level} name={null} />
                        <span>
                          {t(`courses.${row.course}`)}
                          {row.side !== 'single' && (
                            <span className="text-muted-foreground">
                              {' '}
                              · {row.side.toUpperCase()}
                            </span>
                          )}
                        </span>
                      </span>
                    </TableCell>
                    <TableCell className="text-right font-mono font-semibold tabular-nums">
                      {row.score.toLocaleString()}
                    </TableCell>
                    <TableCell className="text-center">
                      <Crown
                        status={
                          view === 'best'
                            ? (row.bestClearStatus ?? row.ClearStatus)
                            : row.ClearStatus
                        }
                      />
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right font-mono text-xs tabular-nums">
                      <span className="text-amber-600 dark:text-amber-400">{row.good}</span> /{' '}
                      <span>{row.ok}</span> /{' '}
                      <span className="text-sky-600 dark:text-sky-400">{row.bad}</span>
                    </TableCell>
                    <TableCell className="text-right font-mono tabular-nums">
                      {row.max_combo}
                    </TableCell>
                    {view === 'best' && (
                      <TableCell className="text-right tabular-nums">
                        {row.playCount ?? 1}
                      </TableCell>
                    )}
                    <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                      {date.format(new Date(row.submittedAt))}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
        {result && pages > 1 && (
          <div className="flex items-center justify-end gap-2">
            <Button
              variant="outline"
              size="icon"
              disabled={page <= 1}
              onClick={() => setPage(page - 1)}
              aria-label={t('scores.previous')}
            >
              <CaretLeftIcon className="size-4" />
            </Button>
            <span className="text-sm tabular-nums text-muted-foreground">
              {page} / {pages}
            </span>
            <Button
              variant="outline"
              size="icon"
              disabled={page >= pages}
              onClick={() => setPage(page + 1)}
              aria-label={t('scores.next')}
            >
              <CaretRightIcon className="size-4" />
            </Button>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function TitlesTab({
  id,
  mine,
  plate,
  onPlate,
}: {
  id: string
  mine: boolean
  plate: Plate
  onPlate: (plate: Plate) => void
}) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const titles = useQuery(playerQueries.heldTitles(id))
  const held = titles.data?.titles
  const [failure, setFailure] = useState('')
  const [saving, setSaving] = useState(false)
  const error = failure || (held ? '' : (titles.error?.message ?? ''))
  const wear = async (titleId: string | null, showDan: boolean) => {
    setSaving(true)
    setFailure('')
    try {
      const next = await api<Plate>(
        endpoints.nameplate,
        jsonRequest('PUT', { titleId, showDan }, session.csrfToken),
      )
      onPlate({ ...next, nickname: plate.nickname, avatarPath: plate.avatarPath })
    } catch (e) {
      setFailure((e as Error).message)
    } finally {
      setSaving(false)
    }
  }
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const date = new Intl.DateTimeFormat(formatLocale(language), { dateStyle: 'medium' })
  return (
    <Card className="rounded-3xl">
      <CardHeader>
        <CardTitle>{t('titles.held')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        {error && <Notice>{error}</Notice>}
        {mine && (
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={plate.showDan}
              disabled={saving}
              onCheckedChange={(checked) => void wear(plate.title?.id ?? null, Boolean(checked))}
            />
            {t('titles.showDan')}
          </label>
        )}
        {!held ? (
          <Skeleton className="h-32 w-full" />
        ) : held.length === 0 ? (
          <p className="py-8 text-center text-muted-foreground">{t('titles.none')}</p>
        ) : (
          <ul className="grid gap-3 sm:grid-cols-2">
            {held.map((h) => {
              const worn = plate.title?.id === h.title.id
              return (
                <li
                  key={h.title.id}
                  className={cn(
                    'space-y-3 rounded-2xl border p-4',
                    worn && 'border-primary ring-2 ring-primary/30',
                  )}
                >
                  <div className="flex justify-center rounded-xl bg-muted/60 px-3 py-5">
                    <TitleBand title={h.title} className="h-7" />
                  </div>
                  <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                    {h.title.visibility === 'private' && <VisibilityMark title={h.title} />}
                    <span>{titleName(h.title, language)}</span>
                    <span>·</span>
                    <span>
                      {h.courseTitle ||
                        (h.service === 'admin'
                          ? t('titles.byAdmin')
                          : h.service === 'rule'
                            ? t('titles.byRule')
                            : h.title.ownerId === id
                              ? t('titles.byMe')
                              : h.service)}
                    </span>
                    <span>·</span>
                    <span>{date.format(new Date(h.grantedAt))}</span>
                  </div>
                  {h.title.description && <p className="text-sm">{h.title.description}</p>}
                  {mine && (
                    <Button
                      size="sm"
                      variant={worn ? 'secondary' : 'default'}
                      disabled={saving}
                      onClick={() => void wear(worn ? null : h.title.id, plate.showDan)}
                    >
                      {worn ? t('titles.takeOff') : t('titles.wear')}
                    </Button>
                  )}
                </li>
              )
            })}
          </ul>
        )}
        {mine && (
          <p className="text-sm text-muted-foreground">
            <Link to={myTitlesPage} className="underline">
              {t('titles.mine')}
            </Link>
            {' · '}
            <Link to="/titles" className="underline">
              {t('titles.catalogLink')}
            </Link>
          </p>
        )}
      </CardContent>
    </Card>
  )
}

function DansTab({ id }: { id: string }) {
  const { t, i18n } = useTranslation()
  const read = useQuery(playerQueries.dans(id))
  const dans = read.data
  const error = dans ? '' : (read.error?.message ?? '')
  const date = new Intl.DateTimeFormat(formatLocale(i18n.resolvedLanguage), { dateStyle: 'medium' })
  if (error) return <Notice>{error}</Notice>
  if (!dans) return <Skeleton className="h-64 w-full rounded-3xl" />
  const byIndex = new Map(dans.badges.map((b) => [b.index, b]))
  return (
    <div className="space-y-6">
      <Card className="rounded-3xl">
        <CardHeader>
          <CardTitle>{t('dans.badges')}</CardTitle>
        </CardHeader>
        <CardContent>
          <ol className="grid grid-cols-5 gap-2 sm:grid-cols-7 lg:grid-cols-10">
            {offeredDans.map(({ name, index }) => {
              const badge = byIndex.get(index)
              return (
                <li
                  key={name}
                  title={badge ? t(verdictKey(badge.verdict)) : t('dans.notYet')}
                  className="flex h-10 items-center justify-center"
                >
                  {badge ? (
                    <DanEmblem
                      index={index}
                      gold={badge.gold}
                      combo={badge.combo}
                      label={name}
                      className="h-full"
                    />
                  ) : (
                    <span className="flex h-full aspect-[72/40] items-center justify-center rounded-[50%] border-2 border-dashed text-sm font-bold text-muted-foreground/60">
                      {name}
                    </span>
                  )}
                </li>
              )
            })}
          </ol>
        </CardContent>
      </Card>
      <Card className="rounded-3xl">
        <CardHeader>
          <CardTitle>{t('dans.history')}</CardTitle>
        </CardHeader>
        <CardContent>
          {dans.history.length === 0 ? (
            <p className="py-8 text-center text-muted-foreground">{t('dans.noHistory')}</p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('dans.course')}</TableHead>
                  <TableHead>{t('dans.result')}</TableHead>
                  <TableHead>{t('dans.date')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {dans.history.map((a, i) => (
                  <TableRow key={i}>
                    <TableCell>
                      <span className="font-medium">
                        {a.courseTitle || (a.dan !== null ? danName(a.dan) : '—')}
                      </span>
                      <Badge variant={a.official ? 'default' : 'secondary'} className="ml-2">
                        {a.official ? t('titles.official') : t('titles.community')}
                      </Badge>
                    </TableCell>
                    <TableCell
                      className={cn(
                        a.verdict === 0 && 'text-muted-foreground',
                        a.verdict >= 4 && 'text-amber-600 dark:text-amber-400',
                        a.verdict >= 1 && a.verdict <= 3 && 'text-red-600 dark:text-red-400',
                      )}
                    >
                      {t(verdictKey(a.verdict))}
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground">
                      {date.format(new Date(a.createdAt))}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
