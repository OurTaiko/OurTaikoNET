import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  ChatCircleIcon,
  LockSimpleIcon,
  LockSimpleOpenIcon,
  MedalIcon,
  PencilSimpleIcon,
  TrashIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from '../api/client'
import { endpoints } from '../api/endpoints'
import { isMissing } from '../api/missing'
import type { Dan, Vote, VoteResult } from '../api/types'
import { chartText } from '../chart-language'
import { CommentSection, danSubject } from '../comments'
import { ReadProblem } from '../components/page-problem'
import { SourceTag } from '../components/source-tag'
import { Badge } from '../components/ui/badge'
import { Button, buttonVariants } from '../components/ui/button'
import { VoteControl } from '../components/vote-control'
import { danNames } from '../dan-names'
import { danTitle } from '../dan-title'
import { usePageMeta } from '../head'
import { cn } from '../lib/utils'
import { useNotification } from '../notification-context'
import { Notice } from '../notifications'
import { TitleBand, profileTitlesPage, useProfileTitles } from '../profile-titles'
import { danKeys, danQueries, invalidateDanList, invalidateDans } from '../queries/dans'
import { queryClient } from '../query/client'
import { danPackAddress } from '../search/catalogs'
import { managesSongs, useSession, type Account } from '../session'
import {
  DanCode,
  DanPlaque,
  FormalBadge,
  HiddenTitle,
  PassLegend,
  PassLine,
  SongLevel,
  panelClassName,
  splitExams,
} from './parts'
import { ChartChanges } from './chart-changes'
import { danActions, givesBadges, isSecret, lockedTitle, packRoles } from './rules'

export function DanPage() {
  const { id = '' } = useParams()
  // What went wrong on one course is not carried to the next.
  return <DanView key={id} id={id} />
}

function DanView({ id }: { id: string }) {
  const { t, i18n } = useTranslation()
  const { commentId } = useParams()
  const session = useSession<Account>()
  const navigate = useNavigate()
  const [actionError, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [deleted, setDeleted] = useState(false)
  const { confirm } = useNotification()
  const { titles: profileTitles, rules: catalogRules } = useProfileTitles()
  const read = useQuery({ ...danQueries.detail(id), enabled: !deleted })
  const dan = read.data ?? null
  // A course names its published packs; those who manage packs are shown the drafts it is in too.
  const { data: allPacks = [] } = useQuery({
    ...danQueries.packs(),
    enabled: packRoles(session.user).manages,
  })
  const packs = [
    ...(dan?.packs ?? []).map((pack) => ({ ...pack, published: true })),
    ...allPacks.filter((pack) => !pack.published && pack.dans.some((inside) => inside.id === id)),
  ]
  // What was read before stays on show when reading it again fails.
  const readProblem = dan ? null : read.error
  const setDan = (change: (current: Dan) => Dan) => {
    queryClient.setQueryData<Dan>(danKeys.detail(id), (current) => current && change(current))
    void invalidateDanList()
  }
  const metaTitle = dan ? danTitle(dan.title, i18n.resolvedLanguage) : undefined
  usePageMeta({
    // A course that is not there is no page to index.
    title: isMissing(readProblem) ? t('dans.notFound') : metaTitle,
    noindex: isMissing(readProblem),
    description: dan
      ? t('meta.dan', {
          title: metaTitle,
          owner: dan.owner || t('dans.unknownOwner'),
          // The songs by name, unless some are hidden: then only how many.
          songs: dan.songs.some((s) => s.hidden)
            ? t('playlists.songCount', { count: dan.songs.length })
            : dan.songs.map((s) => chartText(s, i18n.resolvedLanguage).title).join(' / '),
        })
      : undefined,
  })
  if (readProblem)
    return (
      <ReadProblem
        error={readProblem}
        missing={t('dans.notFound')}
        onRetry={() => void read.refetch()}
      >
        <Link to="/dans">{t('dans.backToAll')}</Link>
      </ReadProblem>
    )
  if (!dan) return <p role="status">{t('dans.loading')}</p>
  const may = danActions(dan, session.user)
  const { whole: wholeExams, bySong: songExams } = splitExams(dan.exams)
  // What passing it gives by rule: the catalog's rules that name this course.
  const given = (catalogRules ?? []).filter(
    (rule) => rule.kind === 'dan_clear' && rule.danId === dan.id,
  )
  const run = async (work: () => Promise<void>) => {
    setBusy(true)
    setError('')
    try {
      await work()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="space-y-6">
      {/* A failed action is told over the course, which stays on show. */}
      {actionError && <Notice>{actionError}</Notice>}
      <header className="flex gap-4 sm:gap-5">
        <DanPlaque dan={dan} size="lg" />
        <div className="min-w-0 flex-1 space-y-2.5 self-center">
          <div className="flex flex-wrap items-center gap-2">
            {dan.formal && <FormalBadge />}
            {dan.fixedAt && (
              <Badge variant="outline" title={t('dans.fixedExplained')}>
                <LockSimpleIcon aria-hidden="true" />
                {t('dans.fixed')}
              </Badge>
            )}
          </div>
          <h1 className="text-3xl leading-[1.18] font-extrabold tracking-tight wrap-anywhere sm:text-4xl">
            {danTitle(dan.title, i18n.resolvedLanguage)}
          </h1>
          <p className="text-sm text-muted-foreground">
            {t('dans.by', { owner: dan.owner || t('dans.unknownOwner') })}
          </p>
        </div>
      </header>
      {dan.songs.some((s) => !s.available) && (
        <Notice>{t(dan.locked ? 'dans.unavailableLocked' : 'dans.unavailableExplained')}</Notice>
      )}
      <ChartChanges dans={[dan]} />
      <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,20rem)]">
        <div className="flex min-w-0 flex-col gap-5">
          <section className={cn(panelClassName, 'space-y-2')} aria-labelledby="dan-songs-heading">
            <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
              <h2 id="dan-songs-heading" className="text-lg font-extrabold">
                {t('dans.songs')}
              </h2>
              {songExams.length > 0 && <PassLegend />}
            </div>
            <ol className="divide-y">
              {dan.songs.map((song, i) => {
                const text = chartText(song, i18n.resolvedLanguage)
                return (
                  <li
                    key={i}
                    className={cn(
                      'flex items-center gap-3 py-3.5',
                      !song.available && 'opacity-60',
                    )}
                  >
                    <span className="w-5 shrink-0 text-center text-lg font-extrabold text-muted-foreground tabular-nums">
                      {i + 1}
                    </span>
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                        {isSecret(song) ? (
                          <HiddenTitle />
                        ) : (
                          // A page of its source: a plain link, which the root follows in place.
                          <a
                            href={`/${song.chart.source}/charts/${encodeURIComponent(song.chart.id)}`}
                            className="min-w-0 font-bold wrap-anywhere hover:underline"
                          >
                            {text.title}
                          </a>
                        )}
                        <SourceTag source={song.chart.source} />
                        {song.hidden && <Badge variant="outline">{t('dans.hiddenTitle')}</Badge>}
                        {!song.available && (
                          <Badge variant="destructive">{t('dans.changed')}</Badge>
                        )}
                      </div>
                      {text.subtitle && (
                        <p className="text-xs wrap-anywhere text-muted-foreground">
                          {text.subtitle}
                        </p>
                      )}
                      {/* What is asked of this song alone stands under it. */}
                      {songExams.some((exam) => exam.value[i]) && (
                        <ul
                          className="flex flex-wrap gap-x-4 gap-y-0.5 text-sm"
                          aria-label={t('dans.exams')}
                        >
                          {songExams.map((exam, n) => {
                            const line = exam.value[i]
                            return (
                              line && (
                                <li key={n}>
                                  <PassLine exam={exam} line={line} />
                                </li>
                              )
                            )
                          })}
                        </ul>
                      )}
                    </div>
                    <SongLevel song={song} />
                  </li>
                )
              })}
            </ol>
          </section>
          {wholeExams.length > 0 && (
            <section
              className={cn(panelClassName, 'space-y-2')}
              aria-labelledby="dan-exams-heading"
            >
              <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
                <h2 id="dan-exams-heading" className="text-lg font-extrabold">
                  {t('dans.wholeExams')}
                </h2>
                <PassLegend />
              </div>
              <ul className="grid gap-x-8 sm:grid-cols-2">
                {wholeExams.map((exam, i) => (
                  <li
                    key={i}
                    className="flex items-baseline justify-between gap-3 border-b py-2.5 text-sm [&>span:last-child]:text-base"
                  >
                    <PassLine exam={exam} line={exam.value} />
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
        <aside className="flex min-w-0 flex-col gap-5">
          <section className={cn(panelClassName, 'space-y-4')} aria-labelledby="dan-code-heading">
            <div className="space-y-2">
              <h2 id="dan-code-heading" className="text-sm font-semibold text-muted-foreground">
                {t('dans.code')}
              </h2>
              <DanCode code={dan.code} size="lg" />
              <p className="text-xs text-muted-foreground">{t('dans.codeUse')}</p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <VoteControl
                size="lg"
                className="rounded-full bg-muted"
                upvotes={dan.upvotes}
                downvotes={dan.downvotes}
                myVote={dan.myVote}
                label={t('interactions.voteOnDan')}
                onVote={(value: Vote) =>
                  api<VoteResult>(
                    endpoints.danVote(dan.id),
                    jsonRequest('PUT', { value }, session.csrfToken),
                  )
                }
                onResult={(result) => setDan((current) => ({ ...current, ...result }))}
              />
              <a
                href="#comments"
                className="inline-flex h-11 items-center gap-1.5 rounded-full px-3 text-sm text-muted-foreground hover:text-foreground"
              >
                <ChatCircleIcon size={18} aria-hidden="true" />
                {t('interactions.commentCount', { count: dan.commentCount })}
              </a>
            </div>
          </section>
          <section
            className={cn(panelClassName, 'space-y-3')}
            aria-labelledby="dan-rewards-heading"
          >
            <h2 id="dan-rewards-heading" className="text-lg font-extrabold">
              {t('dans.rewards')}
            </h2>
            <ul className="space-y-1 text-sm">
              {dan.rewards.dan !== undefined && (
                <li className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                  <MedalIcon className="size-4 shrink-0" aria-hidden="true" />
                  <span>{t('dans.rewardDan', { dan: danNames[dan.rewards.dan] })}</span>
                  {!dan.formal && (
                    <span className="text-muted-foreground">{t('dans.rewardDanNeedsFormal')}</span>
                  )}
                </li>
              )}
              {given.map((rule) => {
                const title =
                  rule.item === 'title'
                    ? profileTitles?.find((p) => p.id === rule.titleId)
                    : undefined
                return (
                  <li key={rule.id} className="flex flex-wrap items-center gap-2">
                    {title ? (
                      <TitleBand title={title} language={i18n.resolvedLanguage} />
                    ) : rule.item === 'title' ? (
                      <code className="text-xs">{rule.titleId}</code>
                    ) : (
                      <span>{t('dans.rewardDonItem')}</span>
                    )}
                    <span>{t(`dans.verdicts.${verdictOf(rule.clear)}`)}</span>
                  </li>
                )
              })}
              {dan.rewards.dan === undefined && given.length === 0 && (
                <li className="text-muted-foreground">{t('dans.noRewards')}</li>
              )}
            </ul>
            <p className="text-xs text-muted-foreground">
              {dan.fixedAt ? t('dans.rewardsByRule') : t('dans.rewardsNeedFixed')}{' '}
              <a
                href={profileTitlesPage}
                target="_blank"
                rel="noopener noreferrer"
                className="underline"
              >
                {t('dans.titleCatalog')}
              </a>
            </p>
          </section>
          {packs.length > 0 && (
            <section
              className={cn(panelClassName, 'space-y-3')}
              aria-labelledby="dan-packs-heading"
            >
              <h2 id="dan-packs-heading" className="text-lg font-extrabold">
                {t('dans.packs.of')}
              </h2>
              <ul className="space-y-1.5 text-sm">
                {packs.map((pack) => (
                  <li key={pack.id} className="flex flex-wrap items-center gap-2">
                    <Link
                      to={danPackAddress(pack.id)}
                      className="font-semibold wrap-anywhere text-link hover:underline"
                    >
                      {danTitle(pack.title, i18n.resolvedLanguage)}
                    </Link>
                    {pack.formal && <FormalBadge gives={givesBadges(pack)} />}
                    {!pack.published && (
                      <Badge variant="outline">{t('dans.packs.unpublished')}</Badge>
                    )}
                  </li>
                ))}
              </ul>
            </section>
          )}
          {dan.locked && (
            <p className="flex items-start gap-2 rounded-[20px] bg-muted p-4 text-sm">
              <LockSimpleIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
              <span>
                <strong className="font-semibold">{t(lockedTitle(dan))}</strong>{' '}
                {t(may.edit ? 'dans.lockedForAdmin' : 'dans.lockedExplained')}
              </span>
            </p>
          )}
          {(may.edit || may.unfix) && (
            <section
              className={cn(panelClassName, 'space-y-3')}
              aria-labelledby="dan-manage-heading"
            >
              <h2 id="dan-manage-heading" className="text-lg font-extrabold">
                {t('messages.manageChart')}
              </h2>
              <div className="flex flex-col gap-2 [&>*]:justify-start">
                {may.edit && (
                  <Link
                    className={buttonVariants({ variant: 'outline' })}
                    to={`/dans/${dan.id}/edit`}
                  >
                    <PencilSimpleIcon aria-hidden="true" />
                    {t('dans.edit')}
                  </Link>
                )}
                {may.fix && (
                  <Button
                    variant="outline"
                    disabled={busy}
                    onClick={async () => {
                      const yes = await confirm({
                        title: t('dans.fix'),
                        message: t('dans.confirmFix'),
                        confirmLabel: t('dans.fix'),
                      })
                      if (!yes) return
                      void run(async () => {
                        const fixed = await api<Dan>(
                          endpoints.danFix(dan.id),
                          jsonRequest('POST', {}, session.csrfToken),
                        )
                        setDan((current) => ({ ...fixed, myVote: current.myVote }))
                        void invalidateDans()
                      })
                    }}
                  >
                    <LockSimpleIcon aria-hidden="true" />
                    {t('dans.fix')}
                  </Button>
                )}
                {may.unfix && (
                  <Button
                    variant="outline"
                    disabled={busy}
                    onClick={async () => {
                      const yes = await confirm({
                        title: t('dans.unfix'),
                        message: t('dans.confirmUnfix'),
                        confirmLabel: t('dans.unfix'),
                      })
                      if (!yes) return
                      void run(async () => {
                        const unfixed = await api<Dan>(
                          endpoints.danFix(dan.id),
                          jsonRequest('DELETE', {}, session.csrfToken),
                        )
                        setDan((current) => ({ ...unfixed, myVote: current.myVote }))
                        void invalidateDans()
                      })
                    }}
                  >
                    <LockSimpleOpenIcon aria-hidden="true" />
                    {t('dans.unfix')}
                  </Button>
                )}
                {may.remove && (
                  <Button
                    variant="destructive"
                    disabled={busy}
                    onClick={async () => {
                      const yes = await confirm({
                        message: t('dans.confirmDelete'),
                        confirmLabel: t('dans.delete'),
                        destructive: true,
                      })
                      if (!yes) return
                      void run(async () => {
                        await api(endpoints.dan(dan.id), {
                          ...jsonRequest('DELETE', {}, session.csrfToken),
                        })
                        // Nothing more is asked of it, and no later visit is shown it from memory.
                        setDeleted(true)
                        queryClient.removeQueries({ queryKey: danKeys.detail(id) })
                        void invalidateDans()
                        navigate('/dans')
                      })
                    }}
                  >
                    <TrashIcon aria-hidden="true" />
                    {t('dans.delete')}
                  </Button>
                )}
              </div>
            </section>
          )}
          {may.changes && <DanChanges dan={dan} />}
        </aside>
      </div>
      <CommentSection
        subject={danSubject(dan, managesSongs(session.user))}
        focusId={commentId}
        onCountChange={(delta) =>
          setDan((current) => ({
            ...current,
            commentCount: Math.max(0, current.commentCount + delta),
          }))
        }
      />
    </div>
  )
}

/** A verdict a rule takes, 1–6, as the locale names it. */
const verdictOf = (clear: number | null) =>
  String(clear !== null && clear >= 1 && clear <= 6 ? clear : 1) as
    '1' | '2' | '3' | '4' | '5' | '6'

/** The requests to change a fixed course, for its maker and the sources' managers: each with how it was
 * decided, and the one waiting to withdraw. */
function DanChanges({ dan }: { dan: Dan }) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const [error, setError] = useState('')
  const read = useQuery(danQueries.changesOf(dan.id))
  const changes = read.data ?? []
  const when = (at: string) =>
    new Date(at).toLocaleString(i18n.resolvedLanguage, { dateStyle: 'medium', timeStyle: 'short' })
  return (
    <section className={cn(panelClassName, 'space-y-3')} aria-labelledby="dan-changes-heading">
      <h2 id="dan-changes-heading" className="text-lg font-extrabold">
        {t('dans.changes')}
      </h2>
      {(error || read.error) && <Notice>{error || read.error?.message}</Notice>}
      {read.isSuccess && changes.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('dans.noChanges')}</p>
      )}
      <ul className="space-y-3 text-sm">
        {changes.map((change) => (
          <li key={change.id} className="space-y-1.5 rounded-[18px] bg-muted p-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant={change.status === 'returned' ? 'destructive' : 'secondary'}>
                {t(`dans.changeStatuses.${change.status}`)}
              </Badge>
              <span className="text-xs text-muted-foreground tabular-nums">
                {when(change.createdAt)}
              </span>
            </div>
            <ol className="list-inside list-decimal text-xs">
              {change.songs.map((song, i) => (
                <li key={i}>
                  {chartText(song, i18n.resolvedLanguage).title || song.chart.id} ·{' '}
                  {t(`dans.courses.${song.chart.course}`)} ★{song.level}
                </li>
              ))}
            </ol>
            <p className="wrap-anywhere whitespace-pre-wrap">{change.request}</p>
            {change.reply && (
              <p className="wrap-anywhere whitespace-pre-wrap text-muted-foreground">
                {t('dans.reply', { reply: change.reply })}
              </p>
            )}
            {change.status === 'pending' && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  setError('')
                  api(
                    endpoints.danChange(dan.id, change.id),
                    jsonRequest('DELETE', {}, session.csrfToken),
                  )
                    .then(() => queryClient.invalidateQueries({ queryKey: danKeys.changes() }))
                    .catch((e: Error) => setError(e.message))
                }}
              >
                {t('dans.withdraw')}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}
