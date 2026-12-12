// A play's own page: what was played and by whom, how it was judged, where it stands on its
// block's leaderboard, the player's other plays of the block, and its recording.
import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from 'react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { useQuery } from '@tanstack/react-query'
import {
  ArrowCounterClockwiseIcon,
  ClockCounterClockwiseIcon,
  ImageIcon,
  LinkSimpleIcon,
  PlayIcon,
  TrophyIcon,
  WarningIcon,
  XIcon,
} from '@phosphor-icons/react'
import { isMissing } from './api/missing'
import type { ChartBase, LeaderboardEntry, PlayOptions, Score, ScoreDetail } from './api/types'
import { chartText } from './chart-language'
import { useChartTja } from './chart-tja'
import { RelativeTime } from './comments'
import { useCardCover } from './components/card-cover'
import { LevelBox } from './components/difficulty-badges'
import { ReadProblem } from './components/page-problem'
import { PlayerLink } from './components/player-link'
import { ProfilePlate } from './components/profile-plate'
import { accuracy, Crown, ScoreRankBadge, trend, useCrownName } from './components/score-marks'
import { SourceTag } from './components/source-tag'
import { Button, buttonVariants } from './components/ui/button'
import { UserAvatar } from './components/user-avatar'
import { blockName, slotKey } from './courses'
import { coverSource } from './cover'
import { formatConstant } from './difficulty-constants'
import { canonicalFileUrl } from './distribution'
import { usePageMeta, type PageMetaProps } from './head'
import { formatLocale, i18n } from './i18n'
import { cn } from './lib/utils'
import { useNotification } from './notification-context'
import { chartQueries } from './queries/charts'
import { scoreQueries } from './queries/scores'
import { scoreCard, scoreCardImage } from './score-card'
import { saveBlob } from './chart-package'
import { SOURCE } from './source'

const EmbeddedPlayer = lazy(() => import('./embedded-player'))

/** A play's page, on its own source. */
export const scorePage = (id: string) => `/scores/${encodeURIComponent(id)}`

/** Where a chart's page opens on one block's leaderboard. */
export const leaderboardPage = (chartId: string, block: { course: string; side?: string }) =>
  `/charts/${encodeURIComponent(chartId)}?board=${encodeURIComponent(slotKey(block))}`

const card = 'min-w-0 rounded-[28px] bg-card p-5 shadow-elev-1 sm:p-7'
const heading = 'flex items-center gap-2 pb-3 text-lg font-extrabold'
const chip =
  'inline-flex h-7 items-center gap-1.5 rounded-full px-3 text-sm font-semibold whitespace-nowrap'

/**
 * What a play's page says of it to link cards. internal/site/head.go's scoreMeta writes the
 * same for readers that do not run this script. One of very many pages alike: not indexed.
 */
function scoreMeta(data: ScoreDetail | undefined, missing: boolean, t: TFunction): PageMetaProps {
  if (missing) return { title: t('plays.notFound'), noindex: true }
  if (!data) return { type: 'article', noindex: true }
  const { title } = chartText(data.chart, i18n.resolvedLanguage)
  const player = data.player.nickname
  return {
    title: t('meta.scoreTitle', { player, title }),
    description: t('meta.score', {
      player,
      title,
      course: `${blockName(data.score)} ★${data.chart.level}`,
      // One way of writing the number for every reader, as head.go writes it.
      score: data.score.score.toLocaleString('en-US'),
    }),
    image: canonicalFileUrl(coverSource(data.chart)) || undefined,
    type: 'article',
    noindex: true,
  }
}

export function ScorePage() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const read = useQuery({ ...scoreQueries.detail(id), enabled: !!id })
  const data = read.data
  // What was read before stays on show when reading it again fails.
  const problem = data ? null : read.error
  usePageMeta(scoreMeta(data, isMissing(problem), t))
  if (!data)
    return problem ? (
      <ReadProblem
        error={problem}
        missing={t('plays.notFound')}
        onRetry={() => void read.refetch()}
      >
        <Link to="/">{t('messages.backToExplore')}</Link>
      </ReadProblem>
    ) : (
      <p role="status" className="text-sm text-muted-foreground">
        {t('plays.loading')}
      </p>
    )
  return <ScoreView key={data.score.id} data={data} />
}

function ScoreView({ data }: { data: ScoreDetail }) {
  const { t, i18n } = useTranslation()
  const { notify } = useNotification()
  const locale = formatLocale(i18n.resolvedLanguage)
  const { score, player, chart: song } = data
  const text = chartText(song, i18n.resolvedLanguage)
  const cover = useCardCover(coverSource(song))
  const crown = useCrownName(score.ClearStatus)
  // The song's whole record: the block's constant, and what a recording is played on.
  const { data: chart = null } = useQuery(chartQueries.detail<ChartBase>(song.id))
  const block = chart?.difficulties.find((d) => d.id === score.difficultyId)
  const rated = block?.constants?.find((r) => r.route === 'master') ?? block?.constants?.[0]
  // A recording fits only the files it was played on.
  const playable = score.hasReplay && score.isLatest
  // ?play=1 opens the recording: a link from a list's replay button, or this page's own.
  const [query, setQuery] = useSearchParams()
  const watching = playable && query.get('play') === '1'
  const watch = (on: boolean) =>
    setQuery(
      (current) => {
        if (on) current.set('play', '1')
        else current.delete('play')
        return current
      },
      { replace: true },
    )
  const copy = () => {
    navigator.clipboard
      .writeText(location.origin + location.pathname)
      .then(() => notify(t('plays.linkCopied'), 'success'))
      .catch(() => notify(t('plays.copyFailed'), 'error'))
  }
  const [drawing, setDrawing] = useState(false)
  // The play as a picture to keep: drawn here, saved as a file.
  const savePicture = () => {
    setDrawing(true)
    const picture = scoreCard(
      data,
      {
        title: text.title,
        subtitle: text.subtitle,
        block: `${blockName(score)} ★${song.level} · ${t(`shell.${SOURCE}`)}`,
        crown,
        labels: {
          good: t('messages.good'),
          ok: t('messages.ok'),
          bad: t('messages.bad'),
          combo: t('plays.maxCombo'),
          accuracy: t('plays.accuracy'),
          rank: t('messages.rank'),
        },
        site: location.host,
      },
      locale,
    )
    scoreCardImage(picture)
      .then((image) =>
        saveBlob(image, `${text.title} ${picture.score}.png`.replace(/[\\/:*?"<>|]/g, '_')),
      )
      .catch(() => notify(t('plays.pictureFailed'), 'error'))
      .finally(() => setDrawing(false))
  }
  const percent = accuracy(score)
  return (
    <div className="flex flex-col gap-5" data-testid="score-page">
      <section className={cn(card, 'flex flex-col gap-6')} aria-labelledby="score-title">
        {/* What was played. */}
        <div className="flex min-w-0 items-center gap-4">
          <Link
            to={`/charts/${encodeURIComponent(song.id)}`}
            className="size-20 shrink-0 overflow-hidden rounded-[20px] bg-muted outline-none focus-visible:ring-3 focus-visible:ring-ring sm:size-24"
            aria-label={text.title}
          >
            {cover.source && (
              <img
                src={cover.source}
                alt=""
                className="size-full object-cover"
                onError={cover.onError}
              />
            )}
          </Link>
          <div className="min-w-0 flex-1 space-y-1.5">
            <h1
              id="score-title"
              className="text-2xl leading-tight font-extrabold tracking-tight wrap-anywhere sm:text-3xl"
            >
              <Link to={`/charts/${encodeURIComponent(song.id)}`} className="hover:underline">
                {text.title}
              </Link>
            </h1>
            {text.subtitle && (
              <p className="text-sm text-muted-foreground wrap-anywhere">{text.subtitle}</p>
            )}
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <LevelBox course={score.course} level={song.level} name={blockName(score)} />
              <span className="font-semibold">{blockName(score)}</span>
              <SourceTag source={SOURCE} />
              {rated && rated.mainConstant > 0 && (
                <span className="text-muted-foreground tabular-nums">
                  {t('constants.main')} {formatConstant(rated.mainConstant)}
                </span>
              )}
              {block?.maker && (
                <span className="truncate text-muted-foreground">{block.maker}</span>
              )}
            </div>
          </div>
        </div>
        {/* How it went, and who played it. */}
        <div className="flex flex-wrap items-center gap-x-8 gap-y-5 border-t pt-6">
          <div className="flex min-w-0 flex-1 items-center gap-5">
            <ScoreRankBadge rank={score.scoreRank} form="medal" />
            <div className="min-w-0 space-y-2">
              <p
                className="text-4xl leading-none font-extrabold tracking-tight tabular-nums sm:text-6xl"
                data-testid="score-value"
              >
                {score.score.toLocaleString(locale)}
              </p>
              <ul className="flex flex-wrap gap-2">
                {crown && (
                  <li className={cn(chip, 'bg-muted')}>
                    <Crown status={score.ClearStatus} className="size-4" />
                    {crown}
                  </li>
                )}
                {data.rank !== null && (
                  <li>
                    <Link
                      to={leaderboardPage(song.id, score)}
                      className={cn(
                        chip,
                        'bg-secondary text-secondary-foreground hover:brightness-95',
                      )}
                    >
                      <TrophyIcon weight="fill" className="size-4" aria-hidden="true" />
                      {t('plays.leaderboardRank', {
                        rank: data.rank.toLocaleString(locale),
                        players: data.players.toLocaleString(locale),
                      })}
                    </Link>
                  </li>
                )}
                {data.personalBest && (
                  <li className={cn(chip, 'bg-muted')}>{t('plays.personalBest')}</li>
                )}
                {!score.isLatest && (
                  <li className={cn(chip, 'bg-muted text-muted-foreground')}>
                    {t('plays.oldVersion')}
                  </li>
                )}
              </ul>
            </div>
          </div>
          <div className="flex min-w-0 items-center gap-3">
            <PlayerLink
              id={player.id}
              className="shrink-0 rounded-full outline-none focus-visible:ring-3 focus-visible:ring-ring"
              aria-label={player.nickname}
            >
              <UserAvatar
                nickname={player.nickname}
                avatarPath={player.avatarPath}
                className="size-12"
              />
            </PlayerLink>
            <div className="min-w-0 space-y-0.5">
              <p className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <PlayerLink id={player.id} className="truncate font-bold hover:underline">
                  {player.nickname}
                </PlayerLink>
                <ProfilePlate userId={player.id} />
              </p>
              <p className="text-sm text-muted-foreground">
                {t('plays.playedAt')} <RelativeTime value={score.submittedAt} />
                {' · '}
                <time dateTime={score.submittedAt}>
                  {new Date(score.submittedAt).toLocaleString(locale, {
                    dateStyle: 'medium',
                    timeStyle: 'short',
                  })}
                </time>
              </p>
            </div>
          </div>
        </div>
        {!score.isLatest && (
          <p className="flex items-start gap-2 rounded-[14px] bg-muted px-4 py-3 text-sm text-muted-foreground">
            <WarningIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
            {t('plays.oldVersionText')}
          </p>
        )}
        {score.isLatest && !data.personalBest && data.bestScoreId && (
          <p className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-[14px] bg-muted px-4 py-3 text-sm text-muted-foreground">
            {t('plays.notBest')}
            <Link
              to={scorePage(data.bestScoreId)}
              className="font-semibold text-link hover:underline"
            >
              {t('plays.seeBest')}
            </Link>
          </p>
        )}
        <div className="flex flex-wrap items-center gap-2">
          {playable &&
            (watching ? (
              <Button variant="secondary" onClick={() => watch(false)}>
                <XIcon aria-hidden="true" />
                {t('plays.closeReplay')}
              </Button>
            ) : (
              <Button onClick={() => watch(true)} data-testid="watch-replay">
                <PlayIcon weight="fill" aria-hidden="true" />
                {t('plays.watchReplay')}
              </Button>
            ))}
          <Button variant="outline" onClick={copy}>
            <LinkSimpleIcon aria-hidden="true" />
            {t('plays.copyLink')}
          </Button>
          <Button
            variant="outline"
            disabled={drawing}
            onClick={savePicture}
            data-testid="save-picture"
          >
            <ImageIcon aria-hidden="true" />
            {t('plays.savePicture')}
          </Button>
          <Link
            to={leaderboardPage(song.id, score)}
            className={buttonVariants({ variant: 'outline' })}
          >
            <TrophyIcon aria-hidden="true" />
            {t('plays.fullLeaderboard')}
          </Link>
          {!score.hasReplay && (
            <span className="text-sm text-muted-foreground">{t('plays.noReplay')}</span>
          )}
        </div>
      </section>

      <Judgements score={score} percent={percent} options={data.options} locale={locale} />

      {watching && (
        <Replay
          scoreId={score.id}
          chart={chart}
          course={slotKey(score)}
          onClose={() => watch(false)}
        />
      )}

      <div className="grid items-start gap-5 lg:grid-cols-2">
        <Standing data={data} locale={locale} />
        <History data={data} locale={locale} />
      </div>
    </div>
  )
}

// The judgements as the game counts them: 良 orange, 可 white, 不可 blue. Fixed colours.
const judgementColors = { good: '#f08a1c', ok: '#c9c5bd', bad: '#4a8fe0' }

function Judgements({
  score,
  percent,
  options,
  locale,
}: {
  score: Score
  percent: number | null
  options: PlayOptions | null
  locale: string
}) {
  const { t } = useTranslation()
  const notes = score.good + score.ok + score.bad
  const number = (n: number) => n.toLocaleString(locale)
  const [adlibGood, adlibOk] = score.adlib
  const tiles: [string, ReactNode, string?][] = [
    [t('messages.good'), number(score.good), judgementColors.good],
    [t('messages.ok'), number(score.ok), judgementColors.ok],
    [t('messages.bad'), number(score.bad), judgementColors.bad],
    [t('plays.accuracy'), percent === null ? '—' : `${percent.toFixed(2)}%`],
    [t('plays.maxCombo'), number(score.max_combo)],
    [t('messages.drumroll'), number(score.drumroll)],
    // What only some charts have, shown when the play hit any.
    ...(adlibGood + adlibOk > 0
      ? [[t('plays.adlib'), `${number(adlibGood)} / ${number(adlibOk)}`] as [string, ReactNode]]
      : []),
    ...(score.mines > 0 ? [[t('plays.mines'), number(score.mines)] as [string, ReactNode]] : []),
  ]
  const chosen = options
    ? [
        ...(options.speed !== 10
          ? [t('plays.speed', { speed: (options.speed / 10).toFixed(1) })]
          : []),
        ...(options.inverse ? [t('plays.inverse')] : []),
        ...(options.display ? [t('plays.display')] : []),
        ...(options.random === 1 ? [t('plays.random1')] : []),
        ...(options.random === 2 ? [t('plays.random2')] : []),
      ]
    : []
  return (
    <section className={card} aria-labelledby="score-judgements">
      <h2 id="score-judgements" className="sr-only">
        {t('plays.judgements')}
      </h2>
      {notes > 0 && (
        <div className="mb-4 flex h-3 overflow-hidden rounded-full bg-muted" aria-hidden="true">
          {(['good', 'ok', 'bad'] as const).map((kind) => (
            <span
              key={kind}
              style={{
                width: `${(score[kind] / notes) * 100}%`,
                background: judgementColors[kind],
              }}
            />
          ))}
        </div>
      )}
      <dl className="grid grid-cols-3 gap-3 sm:grid-cols-[repeat(auto-fit,minmax(7.5rem,1fr))]">
        {tiles.map(([label, value, color]) => (
          <div key={label} className="min-w-0 rounded-[20px] bg-surface-low px-4 py-3">
            <dt className="flex items-center gap-1.5 text-sm text-muted-foreground">
              {color && (
                <span
                  className="size-2.5 rounded-full"
                  style={{ background: color }}
                  aria-hidden="true"
                />
              )}
              {label}
            </dt>
            <dd className="truncate text-2xl font-extrabold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      {chosen.length > 0 && (
        <div className="mt-4 flex flex-wrap items-center gap-2 text-sm">
          <span className="text-muted-foreground">{t('plays.options')}</span>
          <ul className="contents">
            {chosen.map((name) => (
              <li key={name} className="rounded-full border px-3 py-0.5 font-semibold">
                {name}
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

// The recording, played over the chart it was made on. `chart` is null until it has been read.
function Replay({
  scoreId,
  chart,
  course,
  onClose,
}: {
  scoreId: string
  chart: ChartBase | null
  course: string
  onClose: () => void
}) {
  const { t } = useTranslation()
  const recording = useQuery(scoreQueries.replay(scoreId))
  const tja = useChartTja(chart)
  const section = useRef<HTMLElement>(null)
  useEffect(() => {
    section.current?.scrollIntoView({ block: 'nearest' })
  }, [])
  const status =
    'flex min-h-40 flex-col items-center justify-center gap-3 py-6 text-center text-sm text-muted-foreground'
  const error = tja.error || (recording.data ? '' : (recording.error?.message ?? ''))
  return (
    <section
      ref={section}
      className={card}
      aria-label={t('messages.replay')}
      data-testid="score-replay"
    >
      {error ? (
        <div className={status}>
          <p role="alert">{error}</p>
          <Button
            variant="outline"
            onClick={() => {
              if (tja.error) tja.reload()
              if (recording.error) void recording.refetch()
            }}
          >
            <ArrowCounterClockwiseIcon aria-hidden="true" />
            {t('messages.reload')}
          </Button>
        </div>
      ) : !chart || !tja.titled || !recording.data ? (
        <p className={status} role="status">
          {t('messages.loadingChartPreview')}
        </p>
      ) : (
        <Suspense
          fallback={
            <p className={status} role="status">
              {t('messages.loadingChartPreview')}
            </p>
          }
        >
          <EmbeddedPlayer
            chart={chart}
            source={tja.titled}
            course={course}
            replay={recording.data}
            onReplayClose={onClose}
            replayOnly
          />
        </Suspense>
      )}
    </section>
  )
}

// A row of plays on this page: who or when on the left, the score on the right, the whole row a
// link to that play's own page.
function PlayRow({
  to,
  current,
  label,
  children,
}: {
  to: string
  current: boolean
  label: string
  children: ReactNode
}) {
  return (
    <li>
      <Link
        to={to}
        aria-current={current ? 'page' : undefined}
        aria-label={label}
        className="flex min-h-11 items-center gap-3 rounded-[14px] px-3 py-1.5 text-sm outline-none transition-colors hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring aria-[current]:bg-secondary aria-[current]:text-secondary-foreground"
      >
        {children}
      </Link>
    </li>
  )
}

function Standing({ data, locale }: { data: ScoreDetail; locale: string }) {
  const { t } = useTranslation()
  return (
    <section className={card} aria-labelledby="score-standing">
      <h2 id="score-standing" className={heading}>
        <TrophyIcon className="size-5" aria-hidden="true" />
        {t('plays.position')}
      </h2>
      {data.neighbors.length === 0 ? (
        <p className="py-6 text-center text-sm text-muted-foreground">{t('plays.notRanked')}</p>
      ) : (
        <ol className="-mx-3 space-y-0.5" data-testid="score-neighbors">
          {data.neighbors.map((entry: LeaderboardEntry) => (
            <PlayRow
              key={entry.id}
              to={scorePage(entry.id)}
              current={entry.id === data.score.id}
              label={t('plays.open', { player: entry.nickname })}
            >
              <span className="w-10 shrink-0 font-semibold tabular-nums">#{entry.rank}</span>
              <UserAvatar
                nickname={entry.nickname}
                avatarPath={entry.avatarPath}
                className="size-6"
                fallbackClassName="text-xs"
              />
              <span className="min-w-0 flex-1 truncate">{entry.nickname}</span>
              <ScoreRankBadge rank={entry.scoreRank} />
              <span className="font-semibold tabular-nums">
                {entry.score.toLocaleString(locale)}
              </span>
            </PlayRow>
          ))}
        </ol>
      )}
    </section>
  )
}

function History({ data, locale }: { data: ScoreDetail; locale: string }) {
  const { t } = useTranslation()
  const { score, player } = data
  const plays = useQuery(scoreQueries.ofBlock(player.id, score.difficultyId))
  const items = plays.data?.items ?? []
  const line = trend(items.map((item) => item.score).reverse(), 320, 56)
  return (
    <section className={card} aria-labelledby="score-history">
      <h2 id="score-history" className={heading}>
        <ClockCounterClockwiseIcon className="size-5" aria-hidden="true" />
        <span className="min-w-0 flex-1">{t('plays.history')}</span>
        <span className="text-sm font-semibold text-muted-foreground">
          {t('plays.playCount', { count: data.playCount })}
        </span>
      </h2>
      {plays.error && !plays.data ? (
        <div className="flex flex-col items-center gap-3 py-6 text-center text-sm text-muted-foreground">
          <p role="alert">{plays.error.message}</p>
          <Button variant="outline" onClick={() => void plays.refetch()}>
            <ArrowCounterClockwiseIcon aria-hidden="true" />
            {t('messages.reload')}
          </Button>
        </div>
      ) : !plays.data ? (
        <p className="py-6 text-center text-sm text-muted-foreground" role="status">
          {t('plays.loading')}
        </p>
      ) : (
        <>
          {line && (
            <svg
              viewBox="0 0 320 56"
              className="mb-2 h-14 w-full text-primary"
              preserveAspectRatio="none"
              aria-hidden="true"
            >
              <polyline
                points={line}
                fill="none"
                stroke="currentColor"
                strokeWidth="2"
                strokeLinejoin="round"
                strokeLinecap="round"
                vectorEffect="non-scaling-stroke"
              />
            </svg>
          )}
          <ol className="-mx-3 space-y-0.5" data-testid="score-history-list">
            {items.map((item) => (
              <PlayRow
                key={item.id}
                to={scorePage(item.id)}
                current={item.id === score.id}
                label={t('plays.open', { player: player.nickname })}
              >
                <time
                  dateTime={item.submittedAt}
                  className="shrink-0 text-muted-foreground tabular-nums"
                >
                  {new Date(item.submittedAt).toLocaleDateString(locale, {
                    year: 'numeric',
                    month: '2-digit',
                    day: '2-digit',
                  })}
                </time>
                <span className="flex min-w-0 flex-1 items-center gap-2">
                  <Crown status={item.ClearStatus} className="size-4" />
                  <ScoreRankBadge rank={item.scoreRank} />
                  {!item.isLatest && (
                    <span className="truncate text-xs text-muted-foreground">
                      {t('plays.oldVersion')}
                    </span>
                  )}
                </span>
                <span className="font-semibold tabular-nums">
                  {item.score.toLocaleString(locale)}
                </span>
              </PlayRow>
            ))}
          </ol>
          {plays.data.total > items.length && (
            <p className="pt-3 text-center text-xs text-muted-foreground">
              {t('plays.historyMore', { count: items.length })}
            </p>
          )}
        </>
      )}
    </section>
  )
}
