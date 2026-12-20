import { useTranslation } from 'react-i18next'
import { Tabs, TabsContent, TabsList, TabsTrigger } from './components/ui/tabs'
import { cn } from './lib/utils'
import { Button } from './components/ui/button'
import { lazy, Suspense, useEffect, useState } from 'react'
import {
  FileAudioIcon as FileMusic,
  GitBranchIcon,
  PlayIcon,
  TrophyIcon,
  StarIcon,
  ArrowCounterClockwiseIcon as RotateCcw,
} from '@phosphor-icons/react'
import type { ChartBase } from './api/types'
import {
  slotFromKey,
  slotKey,
  sideName,
  groupCourses,
  groupBlock,
  groupLevel,
  groupName,
} from './courses'
import { Notice } from './notifications'
import { useChartTja } from './chart-tja'
import { ChartLeaderboard } from './chart-leaderboard'

export type ActivityTab = 'image' | 'preview' | 'leaderboard'

const ChartPreview = lazy(() => import('./chart-preview'))
const ChartPlayer = lazy(() => import('./chart-player'))
const EmbeddedPlayer = lazy(() => import('./embedded-player'))

const difficultyTabColors = {
  Easy: '[--difficulty-bg:#c2410c]',
  Normal: '[--difficulty-bg:#2f7d32]',
  Hard: '[--difficulty-bg:#1565c0]',
  Oni: '[--difficulty-bg:#c2185b]',
  Edit: '[--difficulty-bg:#6a3fc0]',
}

const tabButtonGroupClassName =
  'shrink-0 gap-0 overflow-hidden rounded-[14px] border border-border bg-card p-0'
const tabButtonClassName =
  'h-full rounded-none px-3 text-muted-foreground shadow-none not-first:border-l! not-first:border-l-border! hover:bg-muted/50 focus-visible:z-10 focus-visible:-ring-offset-2 data-active:bg-muted data-active:text-foreground dark:hover:bg-muted/50 dark:data-active:bg-muted after:hidden'
const difficultyTabClassName =
  'bg-transparent font-bold text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-ring data-active:bg-[var(--difficulty-bg)] data-active:text-white data-active:hover:bg-[var(--difficulty-bg)] data-active:hover:text-white'

// The chart of one block playing: by itself, like a video (the light player), or for the visitor
// to play (practice, the Unity player, which is asked for: it is some 40 MB).
function Playback({
  chart,
  source,
  course,
  playRequest = 0,
}: {
  chart: ChartBase
  source: string
  course: string
  // Counts the presses of the page's own play button: each opens practice.
  playRequest?: number
}) {
  const { t } = useTranslation()
  const [practice, setPractice] = useState(false)
  useEffect(() => {
    if (playRequest) setPractice(true)
  }, [playRequest])
  if (practice)
    return (
      <EmbeddedPlayer
        chart={chart}
        source={source}
        course={course}
        onClose={() => setPractice(false)}
      />
    )
  return (
    <div className="space-y-4">
      <ChartPlayer chart={chart} source={source} course={course} />
      <Button variant="outline" disabled={!source} onClick={() => setPractice(true)}>
        {t('messages.playerPractice')}
      </Button>
    </div>
  )
}

// The chart image of one block, a player playing it, or its leaderboard. A course
// may have a single, a 1P and a 2P chart: one tab per course, then a side
// switch. `course` is the block's key.
// The chosen block is the page's (Detail), so the difficulty constants beside follow it.
export function ChartActivity({
  chart,
  tab,
  onTabChange: setTab,
  course,
  onCourseChange: setCourse,
  playRequest,
  leaderboard = true,
}: {
  chart: ChartBase
  tab: ActivityTab
  onTabChange: (tab: ActivityTab) => void
  course: string
  onCourseChange: (course: string) => void
  // The page's play button, counted by press: the player opens practice on each.
  playRequest?: number
  /** Whether it has a leaderboard: a chart that is not published has none. */
  leaderboard?: boolean
}) {
  const { t } = useTranslation()
  const groups = groupCourses(chart.difficulties)
  const block = slotFromKey(course)
  const group = groups.find((g) => g.base === block.course)
  const { source, titled, error, reload } = useChartTja(chart)
  const status =
    'flex min-h-40 flex-col items-center justify-center gap-3 py-6 text-center text-sm text-muted-foreground'
  return (
    <Tabs
      value={tab}
      onValueChange={(value) => setTab(value as ActivityTab)}
      className="min-w-0 gap-5 rounded-[20px] border border-border bg-card p-5 shadow-drop sm:p-6"
      aria-label={t('messages.chartPreviewAndLeaderboard')}
      data-testid="chart-activity"
    >
      <section
        className="flex min-w-0 flex-wrap items-center justify-between gap-3"
        aria-label={t('messages.chartContentAndDifficultySelection')}
      >
        <TabsList
          aria-label={t('messages.songDetails')}
          className={cn(tabButtonGroupClassName, tab === 'leaderboard' && 'max-lg:hidden')}
        >
          <TabsTrigger value="image" className={tabButtonClassName}>
            <FileMusic size={18} aria-hidden="true" />
            {t('messages.chartImage')}
          </TabsTrigger>
          <TabsTrigger value="preview" className={tabButtonClassName}>
            <PlayIcon size={18} aria-hidden="true" />
            {t('messages.playerTab')}
          </TabsTrigger>
          {/* Below lg the page tabs open the leaderboard. */}
          {leaderboard && (
            <TabsTrigger value="leaderboard" className={cn(tabButtonClassName, 'max-lg:hidden')}>
              <TrophyIcon size={18} aria-hidden="true" />
              {t('messages.leaderboard')}
            </TabsTrigger>
          )}
        </TabsList>
        {/* Below lg the chart tab has the page's own list of difficulties above; the leaderboard
            keeps these. */}
        <div
          className={cn(
            '-mx-1 flex min-w-0 max-w-full items-center gap-3 overflow-x-auto px-1 py-1',
            tab !== 'leaderboard' && 'max-lg:hidden',
          )}
        >
          <Tabs
            value={group?.base ?? ''}
            onValueChange={(value) => {
              const next = groups.find((g) => g.base === value)
              if (!next) return
              setCourse(slotKey(groupBlock(next, block.side)))
            }}
            className="shrink-0"
          >
            <TabsList
              aria-label={t('messages.selectDifficulty')}
              className={tabButtonGroupClassName}
            >
              {groups.map((g) => (
                <TabsTrigger
                  key={g.base}
                  value={g.base}
                  className={`${tabButtonClassName} ${difficultyTabClassName} ${difficultyTabColors[g.base]}`}
                >
                  {groupName(g)}
                  <span
                    className="inline-flex items-center gap-1 tabular-nums"
                    aria-label={g.sides
                      .map((d) => t('common.stars', { count: d.level }))
                      .filter((label, index, all) => all.indexOf(label) === index)
                      .join(' / ')}
                  >
                    <StarIcon weight="fill" className="size-3" aria-hidden="true" />
                    {groupLevel(g)}
                  </span>
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          {group && group.sides.length > 1 && (
            <Tabs
              value={course}
              onValueChange={(value) => setCourse(String(value))}
              className="shrink-0"
            >
              <TabsList
                aria-label={t('messages.selectPlayerSide')}
                className={tabButtonGroupClassName}
              >
                {group.sides.map((d) => (
                  <TabsTrigger key={d.side} value={slotKey(d)} className={tabButtonClassName}>
                    {sideName(d.side)}
                    <span
                      className="inline-flex items-center gap-1 tabular-nums"
                      aria-label={t('common.stars', { count: d.level })}
                    >
                      <StarIcon weight="fill" className="size-3" aria-hidden="true" />
                      {d.level}
                    </span>
                    {d.branching && (
                      <GitBranchIcon className="size-3" aria-label={t('messages.hasBranching')} />
                    )}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
          )}
        </div>
      </section>
      <div className="min-w-0">
        {/* The leaderboard does not need the TJA. */}
        {tab === 'leaderboard' ? (
          <TabsContent value="leaderboard">
            <ChartLeaderboard key={course} chart={chart} course={course} />
          </TabsContent>
        ) : error ? (
          <div className="flex min-h-40 flex-col items-center justify-center gap-3 py-6 text-center">
            <Notice>{error}</Notice>
            <Button variant="outline" size="default" onClick={reload}>
              <RotateCcw size={16} />
              {t('messages.reload')}
            </Button>
          </div>
        ) : !source ? (
          <p className={status} role="status">
            {t('messages.loadingTjaFromServer')}
          </p>
        ) : (
          <>
            <TabsContent value="image">
              {tab === 'image' && (
                <Suspense
                  fallback={
                    <p className={status} role="status">
                      {t('messages.loadingChartPreview')}
                    </p>
                  }
                >
                  <ChartPreview key={course} chart={chart} source={titled} course={course} />
                </Suspense>
              )}
            </TabsContent>
            <TabsContent value="preview">
              {tab === 'preview' && (
                <Suspense
                  fallback={
                    <p className={status} role="status">
                      {t('messages.loadingChartPreview')}
                    </p>
                  }
                >
                  <Playback
                    chart={chart}
                    source={titled}
                    course={course}
                    playRequest={playRequest}
                  />
                </Suspense>
              )}
            </TabsContent>
          </>
        )}
      </div>
    </Tabs>
  )
}
