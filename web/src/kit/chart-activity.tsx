import { useTranslation } from 'react-i18next'
import { Tabs, TabsContent, TabsList, TabsTrigger } from './components/ui/tabs'
import { cn } from './lib/utils'
import { Button } from './components/ui/button'
import { lazy, Suspense, useRef, type ReactNode } from 'react'
import {
  FileAudioIcon as FileMusic,
  GameControllerIcon,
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
import { useDisplayed } from './use-displayed'

// What the chart area shows of one block: the chart playing itself like a video (the light
// player), its picture, the chart for the visitor to play (practice, the Unity player), or its
// leaderboard.
export type ActivityTab = 'preview' | 'image' | 'play' | 'leaderboard'

/** The tab a chart opens on. */
export const defaultActivityTab: ActivityTab = 'preview'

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
// As wide as its name, and no wider than its share when the list has to fit a narrow card.
const contentTabClassName = cn(tabButtonClassName, 'min-w-0 flex-auto')
const difficultyTabClassName =
  'bg-transparent font-bold text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-ring data-active:bg-[var(--difficulty-bg)] data-active:text-white data-active:hover:bg-[var(--difficulty-bg)] data-active:hover:text-white'

// One block of the chart, as its tab shows it. A course may have a single, a 1P and a 2P
// chart: one tab per course, then a side switch. `course` is the block's key.
// The chosen block is the page's (Detail), so the difficulty constants beside follow it.
export function ChartActivity({
  chart,
  tab,
  onTabChange: setTab,
  course,
  onCourseChange: setCourse,
  leaderboard = true,
}: {
  chart: ChartBase
  tab: ActivityTab
  onTabChange: (tab: ActivityTab) => void
  course: string
  onCourseChange: (course: string) => void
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
  // Below lg the page puts this whole area away while another of its sections is on show.
  const panes = useRef<HTMLDivElement>(null)
  const displayed = useDisplayed(panes)
  // Only the tab on show is made, and only while it can be seen: each of the three fetches a
  // good deal, and two of them play sound.
  const pane = (value: ActivityTab, content: ReactNode) => (
    <TabsContent value={value}>
      {tab === value && displayed && (
        <Suspense
          fallback={
            <p className={status} role="status">
              {t('messages.loadingChartPreview')}
            </p>
          }
        >
          {content}
        </Suspense>
      )}
    </TabsContent>
  )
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
          // On a phone the three share the card's width: no icons, and a long name is cut short.
          className={cn(
            tabButtonGroupClassName,
            'max-w-full',
            tab === 'leaderboard' && 'max-lg:hidden',
          )}
        >
          <TabsTrigger value="preview" className={contentTabClassName}>
            <PlayIcon size={18} className="max-sm:hidden" aria-hidden="true" />
            <span className="truncate">{t('messages.chartPreview')}</span>
          </TabsTrigger>
          <TabsTrigger value="image" className={contentTabClassName}>
            <FileMusic size={18} className="max-sm:hidden" aria-hidden="true" />
            <span className="truncate">{t('messages.chartImage')}</span>
          </TabsTrigger>
          {/* Opening it fetches the Unity player, some 40 MB: only when asked for. */}
          <TabsTrigger value="play" className={contentTabClassName}>
            <GameControllerIcon size={18} className="max-sm:hidden" aria-hidden="true" />
            <span className="truncate">{t('messages.playerTab')}</span>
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
      <div ref={panes} className="min-w-0">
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
            {pane('preview', <ChartPlayer chart={chart} source={titled} course={course} />)}
            {pane(
              'image',
              <ChartPreview key={course} chart={chart} source={titled} course={course} />,
            )}
            {pane(
              'play',
              // Closed, here or inside it: back to the chart playing itself.
              <EmbeddedPlayer
                chart={chart}
                source={titled}
                course={course}
                onClose={() => setTab(defaultActivityTab)}
              />,
            )}
          </>
        )}
      </div>
    </Tabs>
  )
}
