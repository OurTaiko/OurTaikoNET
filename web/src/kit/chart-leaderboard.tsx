import { useState } from 'react'
import { Link } from 'react-router-dom'
import { PlayerLink } from './components/player-link'
import { useTranslation } from 'react-i18next'
import { PlayIcon } from '@phosphor-icons/react'
import { queryOptions, useQuery } from '@tanstack/react-query'
import { api } from './api/client'
import { endpoints } from './api/endpoints'
import type { ChartBase, Leaderboard } from './api/types'
import { formatLocale } from './i18n'
import { cn } from './lib/utils'
import { chartKeys } from './queries/charts'
import { Button, buttonVariants } from './components/ui/button'
import { accuracy, Crown, ScoreRankBadge } from './components/score-marks'
import { scorePage } from './score-page'
import { UserAvatar } from './components/user-avatar'
import { ProfilePlate } from './components/profile-plate'
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from './components/ui/table'
import { blockName, slotKey } from './courses'
import { Notice } from './notifications'
import { useSession } from './session'

// Another page keeps the one before on show until it comes; another chart or block does not.
function leaderboardQuery(id: string, difficultyId: number | undefined, page: number) {
  const address = endpoints.leaderboard(id, { ...(difficultyId ? { difficultyId } : {}), page })
  const block = difficultyId ?? 0
  return queryOptions({
    queryKey: [...chartKeys.all(), 'leaderboard', id, block, page] as const,
    queryFn: ({ signal }) => api<Leaderboard>(address, { signal }),
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[3] === id && previousQuery.queryKey[4] === block
        ? previous
        : undefined,
  })
}

// One block's leaderboard: every player once, with their best play on the chart's current
// files. Each play links to its own page, and one whose recording is kept to the recording there.
export function ChartLeaderboard({ chart, course }: { chart: ChartBase; course: string }) {
  const { t, i18n } = useTranslation()
  const [page, setPage] = useState(1)
  const { user } = useSession()
  const { id } = chart
  const difficultyId = chart.difficulties.find((d) => slotKey(d) === course)?.id
  const locale = formatLocale(i18n.resolvedLanguage)
  const board = useQuery(leaderboardQuery(id, difficultyId, page))
  const data = board.data
  // What was read before stays on show when reading it again fails; asking again shows the wait.
  const error = data || board.isFetching ? '' : (board.error?.message ?? '')
  if (error)
    return (
      <div className="flex min-h-40 flex-col items-center justify-center gap-3 py-6 text-center">
        <Notice>{error}</Notice>
        <Button variant="outline" size="default" onClick={() => void board.refetch()}>
          {t('messages.retry')}
        </Button>
      </div>
    )
  if (!data)
    return (
      <p
        className="flex min-h-40 flex-col items-center justify-center gap-3 py-6 text-center text-sm text-muted-foreground"
        role="status"
      >
        {t('messages.loadingLeaderboard')}
      </p>
    )
  const pages = Math.max(1, Math.ceil(data.total / data.pageSize))
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 text-sm [&>span]:text-muted-foreground">
        <strong>{t('common.playerCount', { count: data.total })}</strong>
        <span>{t('messages.bestScoresTiesShareRanks')}</span>
      </div>
      {data.items.length === 0 ? (
        <div className="flex min-h-40 flex-col items-center justify-center gap-3 py-6 text-center">
          <h3 className="text-base font-extrabold">
            {data.total ? t('messages.noScoresOnThisPage') : t('messages.noScoresYet')}
          </h3>
          <p className="text-sm text-muted-foreground">
            {t('messages.playThisDifficultyAndSubmitAScoreToAppearHere')}
          </p>
        </div>
      ) : (
        <div
          className={cn(
            'min-w-0 overflow-x-auto rounded-xl outline-none transition-opacity focus-visible:ring-2 focus-visible:ring-ring',
            board.isPlaceholderData && 'opacity-60',
          )}
          tabIndex={0}
          role="region"
          aria-label={t('messages.scoreRankings')}
        >
          <Table>
            <TableCaption className="sr-only">
              {t('messages.difficultyLeaderboard', {
                difficulty: blockName(course),
              })}
            </TableCaption>
            <TableHeader>
              <TableRow>
                {[
                  t('messages.rank'),
                  t('messages.player'),
                  t('plays.rank'),
                  t('messages.score'),
                  t('plays.accuracy'),
                  t('plays.crownColumn'),
                  t('plays.maxCombo'),
                  t('messages.submitted'),
                ].map((label) => (
                  <TableHead scope="col" key={label}>
                    {label}
                  </TableHead>
                ))}
                <TableHead scope="col">
                  <span className="sr-only">{t('messages.replay')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.items.map((entry) => {
                const percent = accuracy(entry)
                return (
                  <TableRow
                    key={entry.id}
                    className={entry.userId === user?.id ? 'bg-accent/50' : ''}
                  >
                    <TableCell>
                      <span className="font-medium tabular-nums">#{entry.rank}</span>
                    </TableCell>
                    <TableHead scope="row">
                      <PlayerLink
                        className="inline-flex max-w-full items-center gap-2 align-middle text-link hover:underline"
                        id={entry.userId}
                      >
                        <UserAvatar
                          nickname={entry.nickname}
                          avatarPath={entry.avatarPath}
                          className="size-6"
                          fallbackClassName="text-xs"
                        />
                        <span className="truncate">{entry.nickname}</span>
                      </PlayerLink>
                      <ProfilePlate userId={entry.userId} className="ml-2" />
                      {entry.userId === user?.id && (
                        <span className="ml-2 rounded-md bg-secondary px-1.5 py-0.5 text-xs text-secondary-foreground">
                          {t('messages.you')}
                        </span>
                      )}
                    </TableHead>
                    <TableCell>
                      <ScoreRankBadge rank={entry.scoreRank} />
                    </TableCell>
                    {/* The play's own page has the rest: its judgements, its recording. */}
                    <TableCell className="font-semibold tabular-nums">
                      <Link
                        to={scorePage(entry.id)}
                        className="text-link hover:underline"
                        aria-label={t('plays.open', { player: entry.nickname })}
                      >
                        {entry.score.toLocaleString(locale)}
                      </Link>
                    </TableCell>
                    <TableCell className="tabular-nums">
                      {percent === null ? '—' : `${percent.toFixed(2)}%`}
                    </TableCell>
                    <TableCell>
                      <Crown status={entry.ClearStatus} />
                    </TableCell>
                    <TableCell className="tabular-nums">
                      {entry.max_combo.toLocaleString(locale)}
                    </TableCell>
                    <TableCell>
                      <time dateTime={entry.submittedAt}>
                        {new Date(entry.submittedAt).toLocaleDateString(locale)}
                      </time>
                    </TableCell>
                    <TableCell>
                      {entry.hasReplay && (
                        <Link
                          to={`${scorePage(entry.id)}?play=1`}
                          className={buttonVariants({ variant: 'outline', size: 'sm' })}
                          aria-label={t('messages.watchReplayOf', { player: entry.nickname })}
                        >
                          <PlayIcon size={14} aria-hidden="true" />
                          {t('messages.watchReplay')}
                        </Link>
                      )}
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        </div>
      )}
      {pages > 1 && (
        <div className="flex flex-wrap items-center justify-center gap-4 text-sm">
          <Button
            variant="outline"
            size="default"
            disabled={page <= 1}
            onClick={() => setPage((n) => n - 1)}
          >
            {t('messages.previous')}
          </Button>
          <span>{t('messages.pagination', { page, pages })}</span>
          <Button
            variant="outline"
            size="default"
            disabled={page >= pages || page >= 10000}
            onClick={() => setPage((n) => n + 1)}
          >
            {t('messages.next')}
          </Button>
        </div>
      )}
    </div>
  )
}
