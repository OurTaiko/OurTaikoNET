import { useCallback, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { slotFromKey, slotKey } from './courses'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQueries, useQuery } from '@tanstack/react-query'
import { CommentSection, danSubject } from './comments'
import { danTitle } from './dan-title'
export { danTitle }
import { VoteControl, VoteCounts } from './components/vote-control'
import {
  ChatCircleIcon,
  CopyIcon,
  EyeSlashIcon,
  LockSimpleIcon,
  LockSimpleOpenIcon,
  MedalIcon,
  PencilSimpleIcon,
  PlusIcon,
  SealCheckIcon,
  TrashIcon,
  WarningIcon,
  XIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from './api/client'
import { endpoints } from './api/endpoints'
import type { ChartBase, Dan, DanChange, DanExam, DanInput, Vote, VoteResult } from './api/types'
import { chartText } from './chart-language'
import { ChoiceSelect } from './components/choice-select'
import { SearchInput } from './components/search-input'
import { Badge } from './components/ui/badge'
import { Button, buttonVariants } from './components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from './components/ui/card'
import { Checkbox } from './components/ui/checkbox'
import { Input } from './components/ui/input'
import { Label } from './components/ui/label'
import { Modal, Notice } from './notifications'
import { ReadProblem } from './components/page-problem'
import { isMissing } from './api/missing'
import { useNotification } from './notification-context'
import { TitleBand, profileTitlesPage, useProfileTitles } from './profile-titles'
import { Skeleton } from './components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from './components/ui/tabs'
import { Textarea } from './components/ui/textarea'
import { EmptyState } from './components/empty-state'
import { useSession } from './session'
import { cn } from './lib/utils'
import { PageHero } from './components/page-hero'
import { SourceTag } from './components/source-tag'
import { LevelBox } from './components/difficulty-badges'
import { SOURCE } from './source'
import { usePageMeta } from './head'
import { chartQueries } from './queries/charts'
import { danKeys, danQueries, invalidateDanList, invalidateDans } from './queries/dans'
import { queryClient } from './query/client'

// 段位 courses as OurTaikoPlay plays them (one to three songs with conditions). The game reads
// them from this server; passing an official one gives a 段位 badge. A course's maker may fix it:
// its songs and conditions then change only by a request its source's managers approve, and only
// then may the title managers give titles and other items for passing it (rules of kind
// dan_clear, kept with the title catalog).

export const danNames = [
  '初級',
  '十級',
  '九級',
  '八級',
  '七級',
  '六級',
  '五級',
  '四級',
  '三級',
  '二級',
  '一級',
  '初段',
  '二段',
  '三段',
  '四段',
  '五段',
  '六段',
  '七段',
  '八段',
  '九段',
  '十段',
  '玄人',
  '名人',
  '超人',
  '達人',
] as const
const titleLanguages = ['ja', 'en', 'zh', 'ko'] as const
const examTypes = ['gauge', 'good', 'ok', 'bad', 'hits', 'score', 'combo', 'rolls'] as const
const courses = ['Easy', 'Normal', 'Hard', 'Oni', 'Edit'] as const
// The dan box colours of the Nijiiro skin's dan_select/box/folder, which the game draws the
// course's box, its yellow board and its loading plaque with. The skin's 1 is the same wood
// as 0, so it is not offered (the backend refuses it too).
const danColors = [
  { value: 0, name: 'wood', hex: '#FCCB73' },
  { value: 2, name: 'blue', hex: '#47A7B8' },
  { value: 3, name: 'red', hex: '#F15134' },
  { value: 4, name: 'silver', hex: '#D9DEE5' },
  { value: 5, name: 'gold', hex: '#DCC15F' },
  { value: 6, name: 'green', hex: '#499875' },
] as const

function ColorSwatch({ hex }: { hex: string }) {
  return (
    <span
      aria-hidden
      className="inline-block size-3.5 shrink-0 rounded-sm border border-black/20"
      style={{ backgroundColor: hex }}
    />
  )
}
// The game offers 五級 (6) .. 達人 (24); 0–5 exist in the numbering only.
const danFirst = 6

function Line({ value }: { value: number[] | null }) {
  const { t } = useTranslation()
  if (!value) return <span className="text-muted-foreground">—</span>
  return (
    <span className="tabular-nums">
      <span className="text-red-600 dark:text-red-400">{value[0]}</span>
      {value.length > 1 && (
        <>
          {' / '}
          <span className="text-amber-600 dark:text-amber-400">{value[1]}</span>
        </>
      )}
      <span className="sr-only">{value.length > 1 ? t('dans.redGold') : t('dans.red')}</span>
    </span>
  )
}

/** The conditions of a course, a row each, with their lines for the course or each song. */
export function ExamTable({ dan }: { dan: Pick<Dan, 'songs' | 'exams'> }) {
  const { t } = useTranslation()
  return (
    <table className="w-full text-sm">
      <thead className="text-left text-muted-foreground">
        <tr>
          <th className="py-1 font-normal">{t('dans.exam')}</th>
          <th className="py-1 font-normal">{t('dans.whole')}</th>
          {dan.songs.map((_, i) => (
            <th key={i} className="py-1 font-normal">
              {t('dans.songNumber', { number: i + 1 })}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {dan.exams.map((exam, i) => {
          const perSong = isPerSong(exam)
          return (
            <tr key={i} className="border-t">
              <td className="py-2">
                {t(`dans.examTypes.${exam.type}`)} {t(`dans.ranges.${exam.range}`)}
              </td>
              <td className="py-2">{perSong ? '—' : <Line value={exam.value as number[]} />}</td>
              {dan.songs.map((_, song) => (
                <td key={song} className="py-2">
                  {perSong ? (
                    <Line value={(exam.value as (number[] | null)[])[song] ?? null} />
                  ) : (
                    '—'
                  )}
                </td>
              ))}
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

// What stands in for a hidden title: question marks, which read as a kept secret in every
// language and whose number says nothing about the real title.
function HiddenTitle() {
  const { t } = useTranslation()
  return (
    <span
      className="font-medium tracking-widest text-muted-foreground"
      aria-label={t('dans.hiddenTitle')}
    >
      <span aria-hidden="true">？？？</span>
    </span>
  )
}

// A song's place in a course: the course and side in words, then its level box.
function SongLevel({ song }: { song: Dan['songs'][number] }) {
  const { t } = useTranslation()
  return (
    <span className="ml-auto inline-flex shrink-0 items-center gap-2 text-xs text-muted-foreground">
      {t(`dans.courses.${song.chart.course}`)}
      {song.chart.side !== 'single' && ` · ${t(`dans.sides.${song.chart.side}`)}`}
      <LevelBox course={song.chart.course} level={song.level} name={null} />
    </span>
  )
}

// The course's 段位 as a dojo hangs it: a name tag of the course's colour in the game, the rank
// written down it. A course that stands for no rank hangs a blank tag.
const plaqueSizes = {
  // Beside a card of the list.
  sm: { tag: 'w-11 gap-2 rounded-[10px] pt-2 pb-3 sm:w-12', hole: 'size-2', rank: 'text-xl' },
  // Beside the course's own heading.
  lg: {
    tag: 'min-h-28 w-14 gap-2.5 rounded-[12px] pt-2.5 pb-4 sm:w-16',
    hole: 'size-2.5',
    rank: 'text-2xl sm:text-3xl',
  },
}

function DanPlaque({
  dan,
  size = 'sm',
}: {
  dan: Pick<Dan, 'color' | 'rewards'>
  size?: keyof typeof plaqueSizes
}) {
  const { t } = useTranslation()
  const rank = dan.rewards.dan === undefined ? undefined : danNames[dan.rewards.dan]
  const sizes = plaqueSizes[size]
  return (
    <span
      className={cn(
        'flex shrink-0 flex-col items-center self-stretch text-[#2a1c10] shadow-[inset_0_-3px_0_rgb(0_0_0/0.14)]',
        sizes.tag,
      )}
      style={{ background: (danColors.find((c) => c.value === dan.color) ?? danColors[0]).hex }}
    >
      {/* The hole the tag hangs by. */}
      <span aria-hidden="true" className={cn('shrink-0 rounded-full bg-background', sizes.hole)} />
      {rank && (
        <span
          className={cn(
            'leading-none font-black tracking-[0.12em] [writing-mode:vertical-rl]',
            sizes.rank,
          )}
          aria-label={t('dans.rewardDan', { dan: rank })}
        >
          <span aria-hidden="true">{rank}</span>
        </span>
      )}
    </span>
  )
}

const codeSizes = {
  sm: { button: 'h-8 gap-1.5 pr-3 pl-2.5 text-sm tracking-[0.18em]', icon: 'size-3.5' },
  lg: {
    button: 'h-14 w-full justify-center gap-2.5 px-4 text-2xl tracking-[0.3em]',
    icon: 'size-5',
  },
}

// The code is what a player types into the game to play the course: pressing it copies it.
function DanCode({ code, size = 'sm' }: { code: string; size?: keyof typeof codeSizes }) {
  const { t } = useTranslation()
  const { notify } = useNotification()
  const sizes = codeSizes[size]
  return (
    <button
      type="button"
      onClick={() =>
        navigator.clipboard?.writeText(code).then(
          () => notify(t('dans.codeCopied', { code }), 'success'),
          () => notify(code, 'info', t('dans.code')),
        )
      }
      title={t('dans.copyCode')}
      aria-label={t('dans.copyCodeNamed', { code })}
      className={cn(
        'relative z-10 inline-flex shrink-0 items-center rounded-full bg-muted font-mono font-bold outline-none hover:bg-accent hover:text-accent-foreground focus-visible:ring-3 focus-visible:ring-ring',
        sizes.button,
      )}
    >
      <CopyIcon className={cn('shrink-0 text-muted-foreground', sizes.icon)} aria-hidden="true" />
      {code}
    </button>
  )
}

/** The conditions of the whole course, and those with a line for each song. */
function splitExams(exams: DanExam[]) {
  return {
    whole: exams.filter((exam) => !isPerSong(exam)) as (DanExam & { value: number[] })[],
    bySong: exams.filter(isPerSong) as (DanExam & { value: (number[] | null)[] })[],
  }
}

// A condition in full: what is counted, then the lines a red and a gold pass take.
function PassLine({ exam, line }: { exam: DanExam; line: number[] }) {
  const { t } = useTranslation()
  return (
    <>
      <span className="text-muted-foreground">{t(`dans.examTypes.${exam.type}`)}</span>{' '}
      <span className="font-bold" title={t(`dans.ranges.${exam.range}`)}>
        {exam.range === 'more' ? '≥' : '<'} <Line value={line} />
      </span>
    </>
  )
}

// Which colour is which line, said once where lines are shown.
function PassLegend() {
  const { t } = useTranslation()
  return (
    <span
      className="inline-flex shrink-0 items-center gap-3 text-xs text-muted-foreground"
      aria-hidden="true"
    >
      <span className="inline-flex items-center gap-1.5">
        <span className="size-2 rounded-full bg-red-600 dark:bg-red-400" />
        {t('dans.redPass')}
      </span>
      <span className="inline-flex items-center gap-1.5">
        <span className="size-2 rounded-full bg-amber-600 dark:bg-amber-400" />
        {t('dans.goldPass')}
      </span>
    </span>
  )
}

const isPerSong = (exam: DanExam) => Array.isArray(exam.value[0]) || exam.value[0] === null

// A condition in a few words: what is counted and the line a red pass takes.
function ExamLine({ exam, line }: { exam: DanExam; line: number[] }) {
  const { t } = useTranslation()
  return (
    <>
      {t(`dans.examTypes.${exam.type}`)}{' '}
      <span
        className="font-bold text-foreground tabular-nums"
        title={t(`dans.ranges.${exam.range}`)}
      >
        {exam.range === 'more' ? '≥' : '<'} {line[0]}
      </span>
    </>
  )
}

function DanCard({ dan }: { dan: Dan }) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const isOwner = session.user?.id === dan.ownerId
  const unavailable = dan.songs.some((s) => !s.available)
  const { whole: wholeExams, bySong: songExams } = splitExams(dan.exams)
  return (
    // The whole card opens the course (the heading's link is stretched over it); the code is a
    // button of its own above that.
    <article className="relative flex gap-4 rounded-[20px] bg-card p-4 shadow-elev-1 transition-[translate,box-shadow] duration-200 ease-emphasized hover:-translate-y-0.5 hover:shadow-elev-2 has-[h2_a:focus-visible]:ring-3 has-[h2_a:focus-visible]:ring-ring has-[h2_a:focus-visible]:ring-offset-2 motion-reduce:transform-none motion-reduce:transition-none sm:p-5">
      <DanPlaque dan={dan} />
      <div className="flex min-w-0 flex-1 flex-col gap-3.5">
        <header className="space-y-1">
          <div className="flex items-start gap-2">
            <h2 className="min-w-0 flex-1 text-lg leading-snug font-extrabold tracking-tight wrap-anywhere">
              <Link
                to={`/dans/${dan.id}`}
                className="outline-none after:absolute after:inset-0 after:rounded-[20px]"
              >
                {danTitle(dan.title, i18n.resolvedLanguage)}
              </Link>
            </h2>
            {dan.official && (
              <Badge className="shrink-0">
                <SealCheckIcon aria-hidden="true" />
                {t('dans.official')}
              </Badge>
            )}
          </div>
          <p className="truncate text-xs text-muted-foreground">
            {dan.owner || t('dans.unknownOwner')}
          </p>
        </header>
        {unavailable && (
          <p className="flex items-center gap-1.5 text-xs font-medium text-destructive">
            <WarningIcon className="size-3.5 shrink-0" aria-hidden="true" />
            {t('dans.unavailable')}
          </p>
        )}
        <ol className="space-y-1.5 text-sm">
          {dan.songs.map((song, i) => (
            <li
              key={i}
              className={cn('flex min-w-0 items-center gap-2', !song.available && 'opacity-60')}
            >
              <span className="w-4 shrink-0 text-xs text-muted-foreground tabular-nums">
                {i + 1}
              </span>
              <div className="min-w-0 space-y-0.5">
                <div className="flex min-w-0 items-center gap-2">
                  {song.hidden && !isOwner ? (
                    <HiddenTitle />
                  ) : (
                    <span className="truncate font-medium">
                      {chartText(song, i18n.resolvedLanguage).title}
                    </span>
                  )}
                  {/* Only the maker reads a hidden song's name, so only they need telling. */}
                  {song.hidden && isOwner && (
                    <span className="inline-flex shrink-0" title={t('dans.hiddenTitle')}>
                      <EyeSlashIcon className="size-3.5 text-muted-foreground" aria-hidden="true" />
                      <span className="sr-only">{t('dans.hiddenTitle')}</span>
                    </span>
                  )}
                </div>
                {/* What is asked of this song alone stands under it. */}
                {songExams.some((exam) => exam.value[i]) && (
                  <ul
                    className="flex flex-wrap gap-x-3 text-xs text-muted-foreground"
                    aria-label={t('dans.exams')}
                  >
                    {songExams.map((exam, n) => {
                      const line = exam.value[i]
                      return (
                        line && (
                          <li key={n}>
                            <ExamLine exam={exam} line={line} />
                          </li>
                        )
                      )
                    })}
                  </ul>
                )}
              </div>
              <span className="ml-auto inline-flex shrink-0 items-center gap-2 text-xs text-muted-foreground">
                {song.chart.side !== 'single' && t(`dans.sides.${song.chart.side}`)}
                <LevelBox course={song.chart.course} level={song.level} />
              </span>
            </li>
          ))}
        </ol>
        {wholeExams.length > 0 && (
          <ul className="flex flex-wrap gap-1.5" aria-label={t('dans.exams')}>
            {wholeExams.map((exam, i) => (
              <li
                key={i}
                className="rounded-full bg-muted px-2.5 py-1 text-xs text-muted-foreground"
              >
                <ExamLine exam={exam} line={exam.value} />
              </li>
            ))}
          </ul>
        )}
        <footer className="mt-auto flex items-center justify-between gap-3 border-t pt-3">
          <span className="inline-flex min-w-0 items-center gap-3 text-xs text-muted-foreground tabular-nums">
            <VoteCounts upvotes={dan.upvotes} downvotes={dan.downvotes} />
            <span
              className="inline-flex items-center gap-1"
              title={t('interactions.commentCount', { count: dan.commentCount })}
            >
              <ChatCircleIcon className="size-3" aria-hidden="true" />
              <span className="sr-only">
                {t('interactions.commentCount', { count: dan.commentCount })}
              </span>
              <span aria-hidden="true">{dan.commentCount}</span>
            </span>
          </span>
          <DanCode code={dan.code} />
        </footer>
      </div>
    </article>
  )
}

const danFilters = ['all', 'official', 'community'] as const
const danSorts = ['top', 'rank', 'new'] as const
type DanSort = (typeof danSorts)[number]

// Official courses first, then by score, the newer first among equals.
const byTop = (a: Dan, b: Dan) =>
  Number(b.official) - Number(a.official) || b.score - a.score || byNew(a, b)
const byNew = (a: Dan, b: Dan) => b.createdAt.localeCompare(a.createdAt)
// From the lowest rank up; courses that stand for no rank come after them all.
const byRank = (a: Dan, b: Dan) =>
  (a.rewards.dan ?? danNames.length) - (b.rewards.dan ?? danNames.length) || byTop(a, b)
const danOrders: Record<DanSort, (a: Dan, b: Dan) => number> = {
  top: byTop,
  rank: byRank,
  new: byNew,
}

/** Whether a course answers a search: by its name in any language, maker, code, rank or songs. */
function danMatches(dan: Dan, query: string, readsHidden: boolean) {
  const words = [
    ...Object.values(dan.title),
    dan.owner,
    dan.code,
    dan.rewards.dan === undefined ? '' : danNames[dan.rewards.dan],
    // A hidden song is not found by a name the visitor is not shown.
    ...dan.songs
      .filter((song) => !song.hidden || readsHidden)
      .flatMap((song) => [song.title, ...Object.values(song.titleTranslations ?? {})]),
  ]
  return words.some((word) => word?.toLowerCase().includes(query))
}

const noPending = () => {}

export function DansPage() {
  const { t } = useTranslation()
  const session = useSession()
  const list = useQuery(danQueries.list())
  const dans = list.data
  // What was read before stays on show when reading it again fails.
  const error = dans ? '' : (list.error?.message ?? '')
  usePageMeta({ title: t('dans.heading'), description: t('meta.dans') })
  // What is searched and shown is in the address, so coming back from a course keeps it.
  const [params, setParams] = useSearchParams()
  const query = params.get('q') ?? ''
  const filter = danFilters.find((f) => f === params.get('show')) ?? 'all'
  const sort = danSorts.find((s) => s === params.get('sort')) ?? 'top'
  const change = useCallback(
    (name: string, value: string, standard: string) =>
      setParams(
        (current) => {
          const next = new URLSearchParams(current)
          if (value === standard) next.delete(name)
          else next.set(name, value)
          return next
        },
        { replace: true },
      ),
    [setParams],
  )
  const search = useCallback((value: string) => change('q', value.trim(), ''), [change])
  const needle = query.toLowerCase()
  const shown = (dans ?? [])
    .filter((dan) => filter === 'all' || dan.official === (filter === 'official'))
    .filter((dan) => !needle || danMatches(dan, needle, session.user?.id === dan.ownerId))
    .sort(danOrders[sort])
  // Choosing between official and community courses means something once there are both.
  const mixed = !!dans?.some((d) => d.official) && !!dans?.some((d) => !d.official)
  const narrowed = !!needle || filter !== 'all'
  const create = session.user && (
    <Link className={cn(buttonVariants(), 'self-start lg:self-auto')} to="/dans/new">
      <PlusIcon aria-hidden="true" />
      {t('dans.create')}
    </Link>
  )
  return (
    <section className="space-y-6" aria-labelledby="dans-heading">
      <PageHero
        id="dans-heading"
        title={t('dans.heading')}
        note={
          !!dans?.length && (
            <span className="text-sm text-muted-foreground tabular-nums">
              {narrowed
                ? t('dans.countOf', { shown: shown.length, count: dans.length })
                : t('dans.count', { count: dans.length })}
            </span>
          )
        }
        actions={create}
      >
        {!!dans?.length && (
          <div className="flex flex-wrap items-center gap-3">
            {/* A row of its own on a phone, where the choices beside it would squeeze it. */}
            <div className="flex min-w-0 basis-full sm:flex-1 sm:basis-64">
              <SearchInput
                value={query}
                onSearch={search}
                onPendingChange={noPending}
                label={t('dans.search')}
                placeholder={t('dans.searchPlaceholder')}
              />
            </div>
            {mixed && (
              <Tabs value={filter} onValueChange={(value) => change('show', String(value), 'all')}>
                <TabsList aria-label={t('dans.show')}>
                  {danFilters.map((id) => (
                    <TabsTrigger key={id} value={id}>
                      {t(`dans.filters.${id}`)}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </Tabs>
            )}
            <ChoiceSelect
              label={t('dans.sort')}
              value={sort}
              onValueChange={(value) => change('sort', value, 'top')}
              items={danSorts.map((id) => ({ value: id, label: t(`dans.sorts.${id}`) }))}
            />
          </div>
        )}
      </PageHero>
      {error && <Notice>{error}</Notice>}
      {!dans && !error && (
        <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3" role="status">
          <span className="sr-only">{t('dans.loading')}</span>
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-56 rounded-[20px]" />
          ))}
        </div>
      )}
      {dans?.length === 0 && <EmptyState title={t('dans.empty')}>{create}</EmptyState>}
      {!!dans?.length && shown.length === 0 && (
        <EmptyState title={t('dans.noMatch')}>
          <Button variant="outline" onClick={() => setParams({}, { replace: true })}>
            {t('dans.showAll')}
          </Button>
        </EmptyState>
      )}
      <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">
        {shown.map((dan) => (
          <DanCard key={dan.id} dan={dan} />
        ))}
      </div>
    </section>
  )
}

export function DanPage() {
  const { id = '' } = useParams()
  // What went wrong on one course is not carried to the next.
  return <DanView key={id} id={id} />
}

function DanView({ id }: { id: string }) {
  const { t, i18n } = useTranslation()
  const { commentId } = useParams()
  const session = useSession()
  const navigate = useNavigate()
  const [actionError, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [deleted, setDeleted] = useState(false)
  const { confirm } = useNotification()
  const { titles: profileTitles, rules: catalogRules } = useProfileTitles()
  const read = useQuery({ ...danQueries.detail(id), enabled: !deleted })
  const dan = read.data ?? null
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
  const canEdit = session.user && (session.user.id === dan.ownerId || session.user.isAdmin)
  const { whole: wholeExams, bySong: songExams } = splitExams(dan.exams)
  const isOwner = session.user?.id === dan.ownerId
  // What passing it gives by rule: the catalog's rules that name this course.
  const given = (catalogRules ?? []).filter(
    (rule) => rule.kind === 'dan_clear' && rule.source === SOURCE && rule.danId === dan.id,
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
            <SourceTag source={SOURCE} />
            {dan.official ? (
              <Badge>
                <SealCheckIcon aria-hidden="true" />
                {t('dans.official')}
              </Badge>
            ) : (
              <Badge variant="secondary">{t('dans.community')}</Badge>
            )}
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
      {dan.songs.some((s) => !s.available) && <Notice>{t('dans.unavailableExplained')}</Notice>}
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
                        {song.hidden && !isOwner ? (
                          <HiddenTitle />
                        ) : (
                          <Link
                            to={`/charts/${song.chart.id}`}
                            className="min-w-0 font-bold wrap-anywhere hover:underline"
                          >
                            {text.title}
                          </Link>
                        )}
                        {song.hidden && <Badge variant="outline">{t('dans.hiddenTitle')}</Badge>}
                        {!song.available && (
                          <Badge variant="destructive">{t('dans.changed')}</Badge>
                        )}
                      </div>
                      {text.subtitle && !(song.hidden && !isOwner) && (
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
                  {!dan.official && (
                    <span className="text-muted-foreground">
                      {t('dans.rewardDanNeedsOfficial')}
                    </span>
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
          {(canEdit || session.user?.isAdmin) && (
            <section
              className={cn(panelClassName, 'space-y-3')}
              aria-labelledby="dan-manage-heading"
            >
              <h2 id="dan-manage-heading" className="text-lg font-extrabold">
                {t('messages.manageChart')}
              </h2>
              <div className="flex flex-col gap-2 [&>*]:justify-start">
                {canEdit && (
                  <Link
                    className={buttonVariants({ variant: 'outline' })}
                    to={`/dans/${dan.id}/edit`}
                  >
                    <PencilSimpleIcon aria-hidden="true" />
                    {t('dans.edit')}
                  </Link>
                )}
                {session.user?.isAdmin && (
                  <Button
                    variant="outline"
                    disabled={busy}
                    onClick={() =>
                      void run(async () => {
                        await api(
                          endpoints.danOfficial(dan.id),
                          jsonRequest('PUT', { official: !dan.official }, session.csrfToken),
                        )
                        setDan((current) => ({ ...current, official: !dan.official }))
                      })
                    }
                  >
                    <SealCheckIcon aria-hidden="true" />
                    {dan.official ? t('dans.unmarkOfficial') : t('dans.markOfficial')}
                  </Button>
                )}
                {canEdit && !dan.fixedAt && (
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
                      })
                    }}
                  >
                    <LockSimpleIcon aria-hidden="true" />
                    {t('dans.fix')}
                  </Button>
                )}
                {session.user?.isAdmin && dan.fixedAt && (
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
                      })
                    }}
                  >
                    <LockSimpleOpenIcon aria-hidden="true" />
                    {t('dans.unfix')}
                  </Button>
                )}
                {canEdit && (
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
                        void invalidateDanList()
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
          {canEdit && dan.fixedAt && <DanChanges dan={dan} />}
        </aside>
      </div>
      <CommentSection
        subject={danSubject(dan)}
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

const panelClassName = 'rounded-[28px] bg-card p-6 shadow-elev-1'

/** A verdict a rule takes, 1–6, as the locale names it. */
const verdictOf = (clear: number | null) =>
  String(clear !== null && clear >= 1 && clear <= 6 ? clear : 1) as
    '1' | '2' | '3' | '4' | '5' | '6'

/** The requests to change a fixed course, for its maker and the managers: each with how it was
 * decided, and the one waiting to withdraw. */
function DanChanges({ dan }: { dan: Dan }) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const [error, setError] = useState('')
  const key = ['dan-changes', SOURCE, dan.id] as const
  const read = useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      api<{ changes: DanChange[] }>(endpoints.danChanges(dan.id), { signal }).then(
        (answer) => answer.changes,
      ),
  })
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
                    .then(() => queryClient.invalidateQueries({ queryKey: key }))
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

/** The heading of one part of the course form, with its place in the order. */
function StepTitle({ number, children }: { number: number; children: ReactNode }) {
  return (
    <CardTitle className="flex items-center gap-2.5 text-lg font-extrabold">
      <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-secondary text-sm text-secondary-foreground tabular-nums">
        {number}
      </span>
      {children}
    </CardTitle>
  )
}

// Picks one public song (and shows its courses) for a course's slot.
function SongPicker({
  onPick,
  onDismiss,
}: {
  onPick: (chart: ChartBase) => void
  onDismiss: () => void
}) {
  const { t, i18n } = useTranslation()
  const [query, setQuery] = useState('')
  const search = useCallback((value: string) => setQuery(value), [])
  const list = useQuery(chartQueries.list({ q: query, page: 1 }))
  const result = list.data
  const error = result ? '' : (list.error?.message ?? '')
  return (
    <Modal title={t('dans.pickSong')} onDismiss={onDismiss}>
      <SearchInput value={query} onSearch={search} onPendingChange={() => {}} />
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      {!result && !error && <p role="status">{t('dans.loading')}</p>}
      <ul
        className={cn(
          'max-h-80 space-y-2 overflow-y-auto transition-opacity',
          list.isPlaceholderData && 'opacity-60',
        )}
      >
        {result?.items.map((chart) => {
          const text = chartText(chart, i18n.resolvedLanguage)
          return (
            <li key={chart.id}>
              <button
                type="button"
                className="w-full rounded-[20px] border p-3 text-left hover:bg-accent"
                onClick={() => onPick(chart)}
              >
                <span className="block font-medium">{text.title}</span>
                <span className="block text-xs text-muted-foreground">
                  {[text.subtitle, chart.maker || chart.author].filter(Boolean).join(' · ')}
                </span>
              </button>
            </li>
          )
        })}
      </ul>
    </Modal>
  )
}

type SongBlock = { course: string; side: string; level: number }
type SongSlot = {
  chartId: string
  title: string
  /** The blocks the chart has; the maker must pick one (no default). */
  blocks: SongBlock[]
  course: string
  side: string
  hidden: boolean
}
type ExamRow = {
  type: DanExam['type']
  range: 'more' | 'less'
  perSong: boolean
  values: string[][]
}

const sides = ['single', 'p1', 'p2'] as const
/** Every block of the chart, Easy to Edit and single, 1P, 2P: the game plays exactly one. */
function slotBlocks(chart: ChartBase): SongBlock[] {
  return courses.flatMap((course) =>
    sides.flatMap((side) => {
      const d = chart.difficulties.find((x) => x.course === course && x.side === side)
      return d ? [{ course: d.course, side: d.side, level: d.level }] : []
    }),
  )
}

function toExamRows(exams: DanExam[], songs: number): ExamRow[] {
  return exams.map((exam) => {
    const perSong = Array.isArray(exam.value[0]) || exam.value[0] === null
    const line = (v: number[] | null) =>
      v ? [String(v[0]), v.length > 1 ? String(v[1]) : ''] : ['', '']
    return {
      type: exam.type,
      range: exam.range,
      perSong,
      values: perSong
        ? Array.from({ length: songs }, (_, i) =>
            line((exam.value as (number[] | null)[])[i] ?? null),
          )
        : [line(exam.value as number[])],
    }
  })
}

function fromExamRows(rows: ExamRow[], songs: number): DanExam[] {
  const line = ([red, gold]: string[]) =>
    red.trim() === '' ? null : gold.trim() === '' ? [Number(red)] : [Number(red), Number(gold)]
  return rows.map((row) => ({
    type: row.type,
    range: row.range,
    value: row.perSong
      ? Array.from({ length: songs }, (_, i) => line(row.values[i] ?? ['', '']))
      : (line(row.values[0]) ?? []),
  }))
}

export function DanEditorPage() {
  const { id } = useParams()
  // Each course is edited in a form of its own.
  return <DanEditor key={id ?? ''} id={id} />
}

function DanEditor({ id }: { id?: string }) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const navigate = useNavigate()
  const [titles, setTitles] = useState<Record<string, string>>({ ja: '' })
  const [color, setColor] = useState(0)
  const [code, setCode] = useState('')
  const [songs, setSongs] = useState<SongSlot[]>([])
  const [exams, setExams] = useState<ExamRow[]>([
    { type: 'gauge', range: 'more', perSong: false, values: [['100', '']] },
  ])
  const [rewardDan, setRewardDan] = useState('none')
  // A fixed course as it was read: its songs and conditions change only by a request, sent with
  // a reason, while the rest is saved as usual.
  const [fixed, setFixed] = useState<{ songs: DanInput['songs']; exams: DanExam[] } | null>(null)
  const [reason, setReason] = useState('')
  const [picking, setPicking] = useState<number | null>(null)
  const [saveError, setError] = useState('')
  const [busy, setBusy] = useState(false)
  usePageMeta({ title: t(id ? 'dans.editHeading' : 'dans.createHeading'), noindex: true })
  // The form starts from what the server holds now, not from what an earlier page remembers, and
  // once filled it is the maker's: nothing read later is written over it.
  const [seeded, setSeeded] = useState(false)
  const read = useQuery({
    ...danQueries.detail(id ?? ''),
    enabled: !!id,
    refetchOnMount: 'always',
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const dan = read.isSuccess && read.isFetchedAfterMount ? read.data : undefined
  // A chart that cannot be read leaves its song with the one block the course names.
  const charts = useQueries({
    queries: (dan?.songs ?? []).map((song) => ({
      ...chartQueries.detail<ChartBase>(song.chart.id),
      retry: false,
    })),
  })
  if (dan && !seeded && charts.every((chart) => !chart.isPending)) {
    setSeeded(true)
    if (dan.fixedAt)
      setFixed({
        songs: dan.songs.map((s) => ({
          chartId: String(s.chart.id),
          course: s.chart.course,
          side: s.chart.side,
          hidden: s.hidden,
        })),
        // As the form gives them back, so that an untouched form changes nothing.
        exams: fromExamRows(toExamRows(dan.exams, dan.songs.length), dan.songs.length),
      })
    setTitles(dan.title)
    setColor(dan.color)
    setCode(dan.code)
    setExams(toExamRows(dan.exams, dan.songs.length))
    setRewardDan(dan.rewards.dan === undefined ? 'none' : String(dan.rewards.dan))
    setSongs(
      dan.songs.map((s, i) => {
        const chart = charts[i].data
        return {
          chartId: String(s.chart.id),
          title: chartText(s, i18n.resolvedLanguage).title,
          blocks: chart
            ? slotBlocks(chart)
            : [{ course: s.chart.course, side: s.chart.side, level: s.level }],
          course: s.chart.course,
          side: s.chart.side,
          hidden: s.hidden,
        }
      }),
    )
  }
  const error = saveError || (seeded ? '' : (read.error?.message ?? ''))
  if (session.loading) return null
  if (!session.user) return <Notice>{t('dans.signInToEdit')}</Notice>
  const asked = songs.map((s) => ({
    chartId: s.chartId,
    course: s.course,
    side: s.side,
    hidden: s.hidden,
  }))
  const askedExams = fromExamRows(exams, songs.length)
  // Whether the songs (by block, in order) or the conditions of a fixed course were changed.
  const changed =
    !!fixed &&
    (JSON.stringify(asked.map(({ chartId, course, side }) => [chartId, course, side])) !==
      JSON.stringify(fixed.songs.map(({ chartId, course, side }) => [chartId, course, side])) ||
      JSON.stringify(askedExams) !== JSON.stringify(fixed.exams))
  const setSongCount = (next: SongSlot[]) => {
    setSongs(next)
    setExams((rows) =>
      rows.map((row) => ({
        ...row,
        values: row.perSong
          ? Array.from({ length: next.length }, (_, i) => row.values[i] ?? ['', ''])
          : row.values,
      })),
    )
  }
  const save = async (event: FormEvent) => {
    event.preventDefault()
    if (songs.some((s) => !s.side)) {
      setError(t('dans.sideRequired'))
      return
    }
    if (changed && !reason.trim()) {
      setError(t('dans.changeReasonRequired'))
      return
    }
    setBusy(true)
    setError('')
    const body: DanInput = {
      title: Object.fromEntries(Object.entries(titles).filter(([, v]) => v.trim())),
      color,
      // Left empty, a new course draws a code and an edited one keeps its own.
      ...(code.trim() ? { code: code.trim().toUpperCase() } : {}),
      // A fixed course whose songs or conditions are asked to change keeps them as they are, with
      // the hidden songs as they were, until the request is approved.
      songs: changed && fixed ? fixed.songs : asked,
      exams: changed && fixed ? fixed.exams : askedExams,
      rewards: rewardDan === 'none' ? {} : { dan: Number(rewardDan) },
    }
    try {
      const saved = await api<Dan>(
        id ? endpoints.dan(id) : endpoints.dans,
        jsonRequest(id ? 'PUT' : 'POST', body, session.csrfToken),
      )
      if (changed && id) {
        await api<DanChange>(
          endpoints.danChanges(id),
          jsonRequest(
            'POST',
            { songs: asked, exams: askedExams, request: reason.trim() },
            session.csrfToken,
          ),
        )
        void queryClient.invalidateQueries({ queryKey: ['dan-changes', SOURCE, id] })
      }
      queryClient.setQueryData(danKeys.detail(saved.id), saved)
      void invalidateDans()
      navigate(`/dans/${saved.id}`)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form className="space-y-6" onSubmit={(e) => void save(e)}>
      <div className="space-y-1.5">
        <h1 className="text-4xl leading-[1.1] font-extrabold tracking-tight sm:text-5xl">
          {id ? t('dans.editHeading') : t('dans.createHeading')}
        </h1>
      </div>
      {error && <Notice>{error}</Notice>}
      {fixed && (
        <p className="flex items-start gap-2 rounded-[20px] bg-muted p-4 text-sm">
          <LockSimpleIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          {t('dans.fixedNotice')}
        </p>
      )}
      <Card className="rounded-[28px]">
        <CardHeader>
          <StepTitle number={1}>{t('dans.basics')}</StepTitle>
        </CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2">
          {titleLanguages.map((language) => (
            <div key={language} className="space-y-2">
              <Label htmlFor={`dan-title-${language}`}>
                {t('dans.titleIn', { language: t(`dans.languages.${language}`) })}
              </Label>
              <Input
                id={`dan-title-${language}`}
                maxLength={40}
                value={titles[language] ?? ''}
                onChange={(e) => setTitles({ ...titles, [language]: e.target.value })}
              />
            </div>
          ))}
          <ChoiceSelect
            label={t('dans.color')}
            value={String(color)}
            onValueChange={(v) => setColor(Number(v))}
            prefix={
              <ColorSwatch hex={(danColors.find((c) => c.value === color) ?? danColors[0]).hex} />
            }
            items={danColors.map((c) => ({
              value: String(c.value),
              label: t('dans.colorNamed', { name: t(`dans.colors.${c.name}`), number: c.value }),
              icon: <ColorSwatch hex={c.hex} />,
            }))}
          />
          <div className="space-y-2">
            <Label htmlFor="dan-code">{t('dans.code')}</Label>
            <Input
              id="dan-code"
              value={code}
              maxLength={6}
              autoCapitalize="characters"
              autoComplete="off"
              spellCheck={false}
              pattern="[A-Za-z0-9]{6}"
              placeholder={id ? '' : t('dans.codePlaceholder')}
              className="font-mono uppercase tracking-[0.2em]"
              onChange={(e) => setCode(e.target.value.replace(/[^A-Za-z0-9]/g, '').toUpperCase())}
            />
            <p className="text-xs text-muted-foreground">
              {id ? t('dans.codeChange') : t('dans.codeHint')}
            </p>
          </div>
        </CardContent>
      </Card>
      <Card className="rounded-[28px]">
        <CardHeader>
          <StepTitle number={2}>{t('dans.songs')}</StepTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          {songs.map((song, i) => (
            <div key={i} className="flex flex-wrap items-center gap-3 rounded-[20px] border p-3">
              <span className="text-lg font-bold tabular-nums text-muted-foreground">{i + 1}</span>
              <span className="min-w-0 flex-1 truncate font-medium">{song.title}</span>
              <ChoiceSelect
                label={t('dans.side')}
                value={song.side ? slotKey(song) : ''}
                onValueChange={(v) => {
                  const { course, side } = slotFromKey(v)
                  setSongs(songs.map((s, j) => (j === i ? { ...s, course, side } : s)))
                }}
                items={song.blocks.map((b) => ({
                  value: slotKey(b),
                  label: `${t(`dans.courses.${b.course as (typeof courses)[number]}`)} ★${b.level} · ${t(`dans.sides.${b.side as (typeof sides)[number]}`)}`,
                }))}
              />
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={song.hidden}
                  onCheckedChange={(v) =>
                    setSongs(songs.map((s, j) => (j === i ? { ...s, hidden: Boolean(v) } : s)))
                  }
                />
                {t('dans.hidden')}
              </label>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={t('dans.removeSong')}
                onClick={() => setSongCount(songs.filter((_, j) => j !== i))}
              >
                <XIcon aria-hidden="true" />
              </Button>
            </div>
          ))}
          {songs.length < 3 && (
            <Button type="button" variant="outline" onClick={() => setPicking(songs.length)}>
              <PlusIcon aria-hidden="true" />
              {t('dans.addSong')}
            </Button>
          )}
        </CardContent>
      </Card>
      <Card className="rounded-[28px]">
        <CardHeader>
          <StepTitle number={3}>{t('dans.exams')}</StepTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          {exams.map((row, i) => (
            <div key={i} className="space-y-3 rounded-[20px] bg-muted p-4">
              <div className="flex flex-wrap items-center gap-3">
                <ChoiceSelect
                  label={t('dans.exam')}
                  value={row.type}
                  onValueChange={(v) =>
                    setExams(
                      exams.map((r, j) =>
                        j === i
                          ? {
                              ...r,
                              type: v as DanExam['type'],
                              perSong: v === 'gauge' ? false : r.perSong,
                              values: v === 'gauge' ? [r.values[0] ?? ['', '']] : r.values,
                            }
                          : r,
                      ),
                    )
                  }
                  items={examTypes.map((type) => ({
                    value: type,
                    label: t(`dans.examTypes.${type}`),
                  }))}
                />
                <ChoiceSelect
                  label={t('dans.range')}
                  value={row.range}
                  onValueChange={(v) =>
                    setExams(
                      exams.map((r, j) => (j === i ? { ...r, range: v as 'more' | 'less' } : r)),
                    )
                  }
                  items={(['more', 'less'] as const).map((range) => ({
                    value: range,
                    label: t(`dans.ranges.${range}`),
                  }))}
                />
                {row.type !== 'gauge' && (
                  <label className="flex items-center gap-2 text-sm">
                    <Checkbox
                      checked={row.perSong}
                      onCheckedChange={(v) =>
                        setExams(
                          exams.map((r, j) =>
                            j === i
                              ? {
                                  ...r,
                                  perSong: Boolean(v),
                                  values: v
                                    ? Array.from({ length: songs.length }, () => [
                                        ...(r.values[0] ?? ['', '']),
                                      ])
                                    : [r.values[0] ?? ['', '']],
                                }
                              : r,
                          ),
                        )
                      }
                    />
                    {t('dans.perSong')}
                  </label>
                )}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="ml-auto"
                  aria-label={t('dans.removeExam')}
                  onClick={() => setExams(exams.filter((_, j) => j !== i))}
                >
                  <XIcon aria-hidden="true" />
                </Button>
              </div>
              <div className="grid gap-2 sm:grid-cols-3">
                {row.values.map((value, k) => (
                  <div key={k} className="flex items-center gap-2">
                    {row.perSong && (
                      <span className="w-12 shrink-0 text-xs text-muted-foreground">
                        {t('dans.songNumber', { number: k + 1 })}
                      </span>
                    )}
                    <Input
                      inputMode="numeric"
                      aria-label={t('dans.red')}
                      placeholder={t('dans.red')}
                      value={value[0]}
                      onChange={(e) =>
                        setExams(
                          exams.map((r, j) =>
                            j === i
                              ? {
                                  ...r,
                                  values: r.values.map((v, m) =>
                                    m === k ? [e.target.value, v[1]] : v,
                                  ),
                                }
                              : r,
                          ),
                        )
                      }
                    />
                    <Input
                      inputMode="numeric"
                      aria-label={t('dans.gold')}
                      placeholder={t('dans.gold')}
                      value={value[1]}
                      onChange={(e) =>
                        setExams(
                          exams.map((r, j) =>
                            j === i
                              ? {
                                  ...r,
                                  values: r.values.map((v, m) =>
                                    m === k ? [v[0], e.target.value] : v,
                                  ),
                                }
                              : r,
                          ),
                        )
                      }
                    />
                  </div>
                ))}
              </div>
            </div>
          ))}
          {exams.length < 4 && (
            <Button
              type="button"
              variant="outline"
              onClick={() =>
                setExams([
                  ...exams,
                  { type: 'good', range: 'more', perSong: false, values: [['', '']] },
                ])
              }
            >
              <PlusIcon aria-hidden="true" />
              {t('dans.addExam')}
            </Button>
          )}
        </CardContent>
      </Card>
      <Card className="rounded-[28px]">
        <CardHeader>
          <StepTitle number={4}>{t('dans.rewards')}</StepTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <ChoiceSelect
            label={t('dans.rewardDanLabel')}
            value={rewardDan}
            onValueChange={setRewardDan}
            items={[
              { value: 'none', label: t('dans.noDan') },
              ...danNames.map((name, i) => ({ value: String(i), label: name })).slice(danFirst),
            ]}
          />
          <p className="text-xs text-muted-foreground">
            {t('dans.rewardsByRule')}{' '}
            <a
              href={profileTitlesPage}
              target="_blank"
              rel="noopener noreferrer"
              className="underline"
            >
              {t('dans.titleCatalog')}
            </a>
          </p>
        </CardContent>
      </Card>
      {changed && (
        <Card className="rounded-[28px]">
          <CardHeader>
            <StepTitle number={5}>{t('dans.changeReason')}</StepTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            <Label htmlFor="dan-change-reason">{t('dans.changeReasonHint')}</Label>
            <Textarea
              id="dan-change-reason"
              maxLength={500}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </CardContent>
        </Card>
      )}
      {/* Stays in reach while the form scrolls; on a phone it sits above the bottom bar. */}
      <div className="sticky bottom-24 z-10 flex w-fit gap-2 rounded-full bg-card p-2 shadow-elev-2 lg:bottom-4">
        <Button type="submit" disabled={busy || songs.length === 0}>
          {changed ? t('dans.saveAndRequest') : t('dans.save')}
        </Button>
        <Link className={buttonVariants({ variant: 'ghost' })} to={id ? `/dans/${id}` : '/dans'}>
          {t('dans.cancel')}
        </Link>
      </div>
      {picking !== null && (
        <SongPicker
          onDismiss={() => setPicking(null)}
          onPick={(chart) => {
            const blocks = slotBlocks(chart)
            if (blocks.length === 0) {
              setError(t('dans.noPlayableCourse'))
              setPicking(null)
              return
            }
            const text = chartText(chart, i18n.resolvedLanguage)
            // No block is chosen for the maker: the course names the one it plays.
            setSongCount([
              ...songs,
              {
                chartId: String(chart.id),
                title: text.title,
                blocks,
                course: '',
                side: '',
                hidden: false,
              },
            ])
            setPicking(null)
          }}
        />
      )}
    </form>
  )
}
