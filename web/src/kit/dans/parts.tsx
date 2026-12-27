// What the pages about 段位 courses share: a course's name tag, its code, its songs and conditions
// in words, and its card in a list.
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import {
  ChatCircleIcon,
  CopyIcon,
  EyeSlashIcon,
  SealCheckIcon,
  WarningIcon,
} from '@phosphor-icons/react'
import type { Dan, DanExam } from '../api/types'
import { chartText } from '../chart-language'
import { LevelBox } from '../components/difficulty-badges'
import { SourceTag } from '../components/source-tag'
import { Badge } from '../components/ui/badge'
import { VoteCounts } from '../components/vote-control'
import { danHex } from '../dan-colors'
import { danNames } from '../dan-names'
import { danTitle } from '../dan-title'
import { cn } from '../lib/utils'
import { useNotification } from '../notification-context'
import { danAddress } from '../search/catalogs'
import { isSecret, songSources } from './rules'

/** The card a part of a course's or a pack's page stands on. */
export const panelClassName = 'rounded-[28px] bg-card p-6 shadow-elev-1'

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

/** Marks a formal pack and the courses in one: passing them gives the badge of their 段位. */
export function FormalBadge() {
  const { t } = useTranslation()
  return (
    <Badge className="shrink-0" title={t('dans.formalExplained')}>
      <SealCheckIcon aria-hidden="true" />
      {t('dans.formal')}
    </Badge>
  )
}

// What stands in for a hidden title: question marks, which read as a kept secret in every
// language and whose number says nothing about the real title.
export function HiddenTitle() {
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
export function SongLevel({ song }: { song: Dan['songs'][number] }) {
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
  // One of a pack's row of them.
  xs: { tag: 'min-h-12 w-7 gap-1 rounded-[7px] pt-1 pb-1.5', hole: 'size-1.5', rank: 'text-xs' },
  // Beside a card of the list.
  sm: { tag: 'w-11 gap-2 rounded-[10px] pt-2 pb-3 sm:w-12', hole: 'size-2', rank: 'text-xl' },
  // Beside the course's own heading.
  lg: {
    tag: 'min-h-28 w-14 gap-2.5 rounded-[12px] pt-2.5 pb-4 sm:w-16',
    hole: 'size-2.5',
    rank: 'text-2xl sm:text-3xl',
  },
}

export function DanPlaque({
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
      style={{ background: danHex(dan.color) }}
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
export function DanCode({ code, size = 'sm' }: { code: string; size?: keyof typeof codeSizes }) {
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
export function splitExams(exams: DanExam[]) {
  return {
    whole: exams.filter((exam) => !isPerSong(exam)) as (DanExam & { value: number[] })[],
    bySong: exams.filter(isPerSong) as (DanExam & { value: (number[] | null)[] })[],
  }
}

// A condition in full: what is counted, then the lines a red and a gold pass take.
export function PassLine({ exam, line }: { exam: DanExam; line: number[] }) {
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
export function PassLegend() {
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

export function DanCard({ dan }: { dan: Dan }) {
  const { t, i18n } = useTranslation()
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
                to={danAddress(dan.id)}
                className="outline-none after:absolute after:inset-0 after:rounded-[20px]"
              >
                {danTitle(dan.title, i18n.resolvedLanguage)}
              </Link>
            </h2>
            {dan.formal && <FormalBadge />}
          </div>
          <p className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
            <span className="truncate">{dan.owner || t('dans.unknownOwner')}</span>
            {/* Only its songs are of a source; a course may take them from both. */}
            <span className="inline-flex shrink-0 gap-1">
              {songSources(dan.songs).map((source) => (
                <SourceTag key={source} source={source} />
              ))}
            </span>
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
                  {isSecret(song) ? (
                    <HiddenTitle />
                  ) : (
                    <span className="truncate font-medium">
                      {chartText(song, i18n.resolvedLanguage).title}
                    </span>
                  )}
                  {/* Whoever reads a hidden song's name is told that others do not. */}
                  {song.hidden && !isSecret(song) && (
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
