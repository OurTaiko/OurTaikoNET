// A play's own page: what was played and by whom, how it was judged, where it stands on its
// block's leaderboard, the player's other plays of the block, and its recording.
import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from 'react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { useQuery } from '@tanstack/react-query'
import {
  ArrowCounterClockwiseIcon,
  CaretRightIcon,
  ClockCounterClockwiseIcon,
  ImageIcon,
  LinkSimpleIcon,
  MusicNotesIcon,
  PlayIcon,
  TargetIcon,
  TrophyIcon,
  UserIcon,
  UsersIcon,
  WarningIcon,
  XIcon,
} from '@phosphor-icons/react'
import { isMissing } from './api/missing'
import type {
  ChartBase,
  LeaderboardEntry,
  PlayOptions,
  Score,
  ScoreDetail,
  ScoreReplay,
} from './api/types'
import { chartText } from './chart-language'
import { useChartTja } from './chart-tja'
import { RelativeTime } from './comments'
import { useCardCover } from './components/card-cover'
import { LevelBox } from './components/difficulty-badges'
import { ReadProblem } from './components/page-problem'
import { PlayerLink } from './components/player-link'
import { ProfilePlate } from './components/profile-plate'
import {
  accuracy,
  Crown,
  ScoreRankIcon,
  trend,
  TwoPlayerMark,
  useCrownName,
} from './components/score-marks'
import { SourceTag } from './components/source-tag'
import { Button } from './components/ui/button'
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

const ChartPlayer = lazy(() => import('./chart-player'))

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
  return (
    <ScoreView
      key={data.score.id}
      data={data}
      reading={read.isFetching}
      onRead={() => void read.refetch()}
    />
  )
}

// `reading`: what is shown is being read again; `onRead` asks for that.
function ScoreView({
  data,
  reading,
  onRead,
}: {
  data: ScoreDetail
  reading: boolean
  onRead: () => void
}) {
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
  // A recording is played over the files it was played on, which may be gone.
  const playable = score.replayPlayable
  // ?play=1 opens the recording: a link from a list's replay button, or this page's own.
  const [query, setQuery] = useSearchParams()
  const watching = playable && query.get('play') === '1'
  const watch = (on: boolean) => {
    // The partner's play may have come in since the page was read.
    if (on && partnerMissing(data)) onRead()
    setQuery(
      (current) => {
        if (on) current.set('play', '1')
        else current.delete('play')
        return current
      },
      { replace: true },
    )
  }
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
            className="grid size-20 shrink-0 place-items-center overflow-hidden rounded-[20px] bg-muted text-muted-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring"
            aria-label={text.title}
          >
            {cover.source ? (
              <img
                src={cover.source}
                alt=""
                className="size-full object-cover"
                onError={cover.onError}
              />
            ) : (
              <MusicNotesIcon weight="fill" className="size-8" aria-hidden="true" />
            )}
          </Link>
          <div className="min-w-0 flex-1 space-y-1.5">
            <h1
              id="score-title"
              className="text-xl leading-tight font-extrabold tracking-tight wrap-anywhere sm:text-2xl"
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
          <div className="flex min-w-0 flex-1 items-center gap-4 sm:gap-6">
            <ScoreRankIcon rank={score.scoreRank} className="size-24 sm:size-36" />
            <div className="min-w-0 space-y-3">
              <p
                className="text-4xl leading-none font-extrabold tracking-tight tabular-nums sm:text-6xl"
                data-testid="score-value"
              >
                {score.score.toLocaleString(locale)}
              </p>
              <ul className="flex flex-wrap gap-2">
                {!score.scoreRank && (
                  <li className={cn(chip, 'bg-muted text-muted-foreground')}>
                    {t('plays.noRank')}
                  </li>
                )}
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
            <span>
              {t('plays.oldVersionText')}
              {score.hasReplay &&
                ' ' + t(playable ? 'plays.oldVersionReplay' : 'plays.oldVersionReplayGone')}
            </span>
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
          {!score.hasReplay && (
            <span className="text-sm text-muted-foreground">{t('plays.noReplay')}</span>
          )}
        </div>
      </section>

      {data.seat && <Together data={data} seat={data.seat} locale={locale} />}

      <Judgements score={score} percent={percent} options={data.options} locale={locale} />

      {watching && <Replay data={data} reading={reading} chart={chart} />}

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
  const share = (n: number) => (notes > 0 ? (n / notes) * 100 : 0)
  const [adlibGood, adlibOk] = score.adlib
  const kinds = [
    { kind: 'good', name: t('messages.good') },
    { kind: 'ok', name: t('messages.ok') },
    { kind: 'bad', name: t('messages.bad') },
  ] as const
  const counts: [string, string][] = [
    [t('plays.maxCombo'), number(score.max_combo)],
    [t('messages.drumroll'), number(score.drumroll)],
    // What only some charts have, shown when the play hit any.
    ...(adlibGood + adlibOk > 0
      ? [[t('plays.adlib'), `${number(adlibGood)} / ${number(adlibOk)}`] as [string, string]]
      : []),
    ...(score.mines > 0 ? [[t('plays.mines'), number(score.mines)] as [string, string]] : []),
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
      <h2 id="score-judgements" className={heading}>
        <TargetIcon className="size-5" aria-hidden="true" />
        {t('plays.judgements')}
      </h2>
      <div className="flex flex-col gap-x-12 gap-y-5 md:flex-row md:items-center">
        <dl className="shrink-0">
          <dt className="text-sm text-muted-foreground">{t('plays.accuracy')}</dt>
          <dd className="text-4xl font-extrabold tracking-tight tabular-nums">
            {percent === null ? '—' : `${percent.toFixed(2)}%`}
          </dd>
        </dl>
        <div className="min-w-0 flex-1">
          {notes > 0 && (
            <div
              className="mb-3 flex h-3 gap-0.5 overflow-hidden rounded-full bg-muted"
              aria-hidden="true"
            >
              {kinds.map(
                ({ kind }) =>
                  score[kind] > 0 && (
                    <span
                      key={kind}
                      // One 不可 among a thousand notes still shows.
                      className="min-w-1"
                      style={{
                        flexGrow: score[kind],
                        flexBasis: 0,
                        background: judgementColors[kind],
                      }}
                    />
                  ),
              )}
            </div>
          )}
          <dl className="grid grid-cols-3 gap-3">
            {kinds.map(({ kind, name }) => (
              <div key={kind} className="min-w-0">
                <dt className="flex items-center gap-1.5 text-sm text-muted-foreground">
                  <span
                    className="size-2.5 shrink-0 rounded-full"
                    style={{ background: judgementColors[kind] }}
                    aria-hidden="true"
                  />
                  <span className="truncate">{name}</span>
                </dt>
                <dd className="flex flex-wrap items-baseline gap-x-2 tabular-nums">
                  <span className="text-2xl font-extrabold">{number(score[kind])}</span>
                  {notes > 0 && (
                    <span className="text-sm text-muted-foreground">
                      {share(score[kind]).toFixed(1)}%
                    </span>
                  )}
                </dd>
              </div>
            ))}
          </dl>
        </div>
      </div>
      <dl className="mt-5 flex flex-wrap items-center gap-x-8 gap-y-3 border-t pt-4 text-sm">
        {counts.map(([label, value]) => (
          <div key={label} className="flex items-baseline gap-2">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="text-lg font-extrabold tabular-nums">{value}</dd>
          </div>
        ))}
        {chosen.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            <dt className="text-muted-foreground">{t('plays.options')}</dt>
            {chosen.map((name) => (
              <dd key={name} className="rounded-full border px-3 py-0.5 font-semibold">
                {name}
              </dd>
            ))}
          </div>
        )}
      </dl>
    </section>
  )
}

/** What the player shows of a play: its recording, and with the partner's beside it 1P's first. */
export function lanes(own: ScoreReplay, theirs: ScoreReplay | null, seat: ScoreDetail['seat']) {
  const [replay, second] = theirs && seat === 2 ? [theirs, own] : [own, theirs]
  return { course: slotKey(replay.score), replay, second }
}

/**
 * What a play by two lacks of its partner's for their recordings to be shown together; null where
 * nothing does, and for a play by one, who has no partner. Whether the two fit the same files is
 * known once both are read (sameFiles).
 */
function partnerMissing({ score, partner }: ScoreDetail) {
  if (!score.twoPlayer) return null
  if (!partner) return 'absent'
  if (!partner.score.hasReplay) return 'noReplay'
  return partner.score.replayPlayable ? null : 'outdated'
}

/**
 * Whether two recordings were made on the same files. The two of a play are, unless the chart's
 * were replaced between the one score's arrival and the other's.
 */
const sameFiles = (one: ScoreReplay, other: ScoreReplay) =>
  one.files?.tja.sha256 === other.files?.tja.sha256 &&
  one.files?.audio.sha256 === other.files?.audio.sha256

// The recording, played over the files it was made on; with the partner's, on two lanes, for a
// play by two, the same whichever of the two it was opened from. `chart` is null until it has
// been read.
function Replay({
  data,
  reading,
  chart,
}: {
  data: ScoreDetail
  reading: boolean
  chart: ChartBase | null
}) {
  const { t } = useTranslation()
  const recording = useQuery(scoreQueries.replay(data.score.id))
  // Whom it is shown with is settled as it is opened, once the page is not showing what an earlier
  // visit read: a partner's play that arrives or is deleted while this one is being watched would
  // otherwise start it anew.
  const [opened, setOpened] = useState(reading ? null : data)
  if (!opened && !reading) setOpened(data)
  const missing = opened && partnerMissing(opened)
  const partner = (!missing && opened?.partner) || null
  const beside = useQuery({
    ...scoreQueries.partnerReplay(partner?.score.id ?? ''),
    enabled: partner !== null,
  })
  // The player could not show the two together.
  const [unplayable, setUnplayable] = useState(false)
  const apart = !!recording.data && !!beside.data && !sameFiles(recording.data, beside.data)
  const theirs = (partner && !unplayable && !apart && beside.data) || null
  const waiting = !opened || (partner !== null && beside.isPending)
  // Why a play by two is shown as if it were one's.
  const alone =
    missing ??
    (!partner || theirs
      ? null
      : apart
        ? 'outdated'
        : unplayable
          ? 'unplayable'
          : isMissing(beside.error)
            ? 'absent'
            : 'unread')
  const files = recording.data?.files
  const tja = useChartTja(chart, files?.tja ?? null)
  const section = useRef<HTMLElement>(null)
  useEffect(() => {
    section.current?.scrollIntoView({ block: 'nearest' })
  }, [])
  const status =
    'flex min-h-40 flex-col items-center justify-center gap-3 py-6 text-center text-sm text-muted-foreground'
  const error =
    tja.error ||
    (recording.data
      ? // Gone since the page was read, with a play that says it can be watched.
        files
        ? ''
        : t('plays.oldVersionReplayGone')
      : (recording.error?.message ?? ''))
  // Whatever failed is asked for again, the two together first: what kept them apart may have
  // been what kept the one from playing too.
  const reload = () => {
    setUnplayable(false)
    if (tja.error) tja.reload()
    // A chart replaced meanwhile: the recording now says other files.
    if (tja.error || recording.error || !files) void recording.refetch()
    if (beside.error) void beside.refetch()
  }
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
          <Button variant="outline" onClick={reload}>
            <ArrowCounterClockwiseIcon aria-hidden="true" />
            {t('messages.reload')}
          </Button>
        </div>
      ) : !chart || !tja.titled || !recording.data || waiting ? (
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
          <ChartPlayer
            chart={chart}
            source={tja.titled}
            seat={opened.seat ?? 1}
            note={alone ? t(`plays.partnerReplay.${alone}`) : undefined}
            onSecondFailed={() => setUnplayable(true)}
            onReload={reload}
            {...lanes(recording.data, theirs, opened.seat)}
          />
        </Suspense>
      )}
    </section>
  )
}

// A row of plays on this page: who or when on the left, the score on the right, the whole row a
// link to that play's own page, named by all it shows.
function PlayRow({ to, current, children }: { to: string; current: boolean; children: ReactNode }) {
  return (
    <li>
      <Link
        to={to}
        aria-current={current ? 'page' : undefined}
        className="flex min-h-11 items-center gap-3 rounded-[14px] px-3 py-1.5 text-sm outline-none transition-colors hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring aria-[current]:bg-secondary aria-[current]:text-secondary-foreground"
      >
        {children}
      </Link>
    </li>
  )
}

// The two who played this together, 1P first, each with their own play. The other player's score
// is uploaded by itself, so it may come later than this one, and may be deleted by itself: without
// it their seat is kept empty. A card too narrow for a readable name in one line (a 320px screen)
// leaves the avatars out and puts the crown above the score.
function Together({ data, seat, locale }: { data: ScoreDetail; seat: 1 | 2; locale: string }) {
  const { t } = useTranslation()
  const { score, player, chart, partner } = data
  const own = { seat, score, level: chart.level, player }
  return (
    <section
      className={cn(card, '@container')}
      aria-labelledby="score-together"
      data-testid="score-together"
    >
      <h2 id="score-together" className={cn(heading, 'flex-wrap')}>
        <UsersIcon className="size-5 shrink-0" aria-hidden="true" />
        {t('plays.together')}
        <TwoPlayerMark play={score} />
      </h2>
      <ol className="-mx-3 grid grid-cols-1 gap-x-3 gap-y-0.5 @3xl:grid-cols-2">
        {([1, 2] as const).map((number) => {
          const play = number === seat ? own : partner
          if (!play)
            return (
              <li
                key={number}
                className="flex min-h-14 items-center gap-3 px-3 py-1.5 text-sm text-muted-foreground"
              >
                <SeatLabel seat={number} />
                <span className="hidden size-9 shrink-0 place-items-center rounded-full border border-dashed border-input @[19rem]:grid">
                  <UserIcon className="size-4" aria-hidden="true" />
                </span>
                {t('plays.partnerAbsent')}
              </li>
            )
          return (
            <PlayRow key={number} to={scorePage(play.score.id)} current={number === seat}>
              <SeatLabel seat={number} />
              <UserAvatar
                nickname={play.player.nickname}
                avatarPath={play.player.avatarPath}
                className="hidden size-9 @[19rem]:flex"
              />
              <span className="min-w-0 flex-1 leading-tight">
                <span className="block truncate font-bold">{play.player.nickname}</span>
                <span className="block truncate text-xs text-muted-foreground">
                  {blockName(play.score)}
                </span>
              </span>
              <LevelBox course={play.score.course} level={play.level} name={null} />
              <span className="flex shrink-0 flex-col items-end @[19rem]:flex-row @[19rem]:items-center @[19rem]:gap-3">
                <span className="grid size-5 shrink-0 place-items-center">
                  {play.score.ClearStatus > 0 && <Crown status={play.score.ClearStatus} />}
                </span>
                <span className="min-w-16 shrink-0 text-right font-semibold tabular-nums">
                  {play.score.score.toLocaleString(locale)}
                </span>
              </span>
            </PlayRow>
          )
        })}
      </ol>
    </section>
  )
}

function SeatLabel({ seat }: { seat: 1 | 2 }) {
  return <span className="w-5 shrink-0 font-extrabold tabular-nums">{seat}P</span>
}

function Standing({ data, locale }: { data: ScoreDetail; locale: string }) {
  const { t } = useTranslation()
  return (
    <section className={card} aria-labelledby="score-standing">
      <h2 id="score-standing" className={heading}>
        <TrophyIcon className="size-5 shrink-0" aria-hidden="true" />
        <span className="min-w-0 flex-1">{t('plays.position')}</span>
        <Link
          to={leaderboardPage(data.chart.id, data.score)}
          className="inline-flex shrink-0 items-center gap-0.5 rounded-md text-sm font-semibold text-link outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring"
        >
          {t('plays.fullLeaderboard')}
          <CaretRightIcon className="size-4" aria-hidden="true" />
        </Link>
      </h2>
      {data.neighbors.length === 0 ? (
        <p className="py-6 text-center text-sm text-muted-foreground">{t('plays.notRanked')}</p>
      ) : (
        <ol className="-mx-3 space-y-0.5" data-testid="score-neighbors">
          {data.neighbors.map((entry: LeaderboardEntry) => (
            <PlayRow key={entry.id} to={scorePage(entry.id)} current={entry.id === data.score.id}>
              <span className="w-10 shrink-0 font-semibold tabular-nums">#{entry.rank}</span>
              <UserAvatar
                nickname={entry.nickname}
                avatarPath={entry.avatarPath}
                className="size-6"
                fallbackClassName="text-xs"
              />
              <span className="min-w-0 flex-1 truncate">{entry.nickname}</span>
              <ScoreRankIcon rank={entry.scoreRank} />
              <span className="min-w-20 shrink-0 text-right leading-tight tabular-nums">
                <span className="block font-semibold">{entry.score.toLocaleString(locale)}</span>
                {/* How far ahead of or behind this page's play. */}
                {entry.score !== data.score.score && (
                  <span className="block text-xs text-muted-foreground">
                    {(entry.score - data.score.score).toLocaleString(locale, {
                      signDisplay: 'always',
                    })}
                  </span>
                )}
              </span>
            </PlayRow>
          ))}
        </ol>
      )}
    </section>
  )
}

// How many of the player's plays are listed before the rest is asked for.
const historyRows = 8

function History({ data, locale }: { data: ScoreDetail; locale: string }) {
  const { t } = useTranslation()
  const { score, player } = data
  const plays = useQuery(scoreQueries.ofBlock(player.id, score.difficultyId))
  const items = plays.data?.items ?? []
  const current = items.findIndex((item) => item.id === score.id)
  const [expanded, setExpanded] = useState(false)
  // The page's own play is always among the rows shown.
  const rows = expanded || current >= historyRows ? items : items.slice(0, historyRows)
  // In percent of the box, oldest first: the newest play is the last point.
  const line = trend(items.map((item) => item.score).reverse(), 100, 100, 6)
  const here = current < 0 ? undefined : line[line.length - 1 - current]
  return (
    <section className={card} aria-labelledby="score-history">
      <h2 id="score-history" className={heading}>
        <ClockCounterClockwiseIcon className="size-5 shrink-0" aria-hidden="true" />
        <span className="min-w-0 flex-1">{t('plays.history')}</span>
        <span className="shrink-0 text-sm font-semibold text-muted-foreground">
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
          {line.length > 0 && (
            <div className="relative mb-3 h-16 rounded-[14px] bg-surface-low" aria-hidden="true">
              <svg
                viewBox="0 0 100 100"
                className="size-full text-primary"
                preserveAspectRatio="none"
              >
                <polyline
                  points={line.map((point) => point.join(',')).join(' ')}
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="2"
                  strokeLinejoin="round"
                  strokeLinecap="round"
                  vectorEffect="non-scaling-stroke"
                />
              </svg>
              {/* This page's play on the line; outside the drawing, which is stretched. */}
              {here && (
                <span
                  className="absolute size-3 -translate-1/2 rounded-full border-2 border-card bg-primary"
                  style={{ left: `${here[0]}%`, top: `${here[1]}%` }}
                />
              )}
            </div>
          )}
          <ol className="-mx-3 space-y-0.5" data-testid="score-history-list">
            {rows.map((item) => (
              <PlayRow key={item.id} to={scorePage(item.id)} current={item.id === score.id}>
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
                  {/* Each mark keeps its place, so rows without one stay in line. */}
                  <span className="grid size-8 shrink-0 place-items-center">
                    <ScoreRankIcon rank={item.scoreRank} />
                  </span>
                  <span className="grid size-4 shrink-0 place-items-center">
                    {item.ClearStatus > 0 && <Crown status={item.ClearStatus} className="size-4" />}
                  </span>
                  {item.id === data.bestScoreId && data.playCount > 1 && (
                    <span className="truncate text-xs font-semibold">
                      {t('plays.personalBest')}
                    </span>
                  )}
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
          {rows.length < items.length && (
            <Button variant="outline" className="mt-3 w-full" onClick={() => setExpanded(true)}>
              {t('plays.historyAll', { count: items.length })}
            </Button>
          )}
          {rows.length === items.length && plays.data.total > items.length && (
            <p className="pt-3 text-center text-xs text-muted-foreground">
              {t('plays.historyMore', { count: items.length })}
            </p>
          )}
        </>
      )}
    </section>
  )
}
