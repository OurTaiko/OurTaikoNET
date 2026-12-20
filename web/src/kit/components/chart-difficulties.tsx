import type { Ref } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CaretRightIcon,
  CheckIcon,
  GitBranchIcon,
  PencilSimpleLineIcon,
} from '@phosphor-icons/react'
import type { Difficulty } from '../api/types'
import { defaultConstants } from '../chart-difficulty'
import {
  blockName,
  groupBlock,
  groupLevel,
  groupName,
  sideName,
  slotKey,
  type CourseGroup,
} from '../courses'
import { formatConstant } from '../difficulty-constants'
import { cn } from '../lib/utils'
import { LevelBox } from './difficulty-badges'
import { MyRecord } from './my-record'

type DifficultyListProps = {
  groups: CourseGroup[]
  chosen: Difficulty
  onChoose: (course: string) => void
}

/** Shortcuts on the phone's About tab open the full selector on the Chart tab. */
export function DifficultyShortcuts({ groups, chosen, onChoose }: DifficultyListProps) {
  const { t } = useTranslation()
  const short = groups.length <= 2
  return (
    <ul aria-label={t('messages.selectDifficulty')} className="flex flex-wrap gap-1.5 lg:hidden">
      {groups.map((group) => {
        const d = groupBlock(group, chosen.side)
        return (
          <li key={group.base} className="min-w-12 flex-1">
            <button
              type="button"
              aria-current={d === chosen}
              aria-label={`${t('messages.chartTab')} · ${blockName(d)} ★${d.level}`}
              onClick={() => onChoose(slotKey(d))}
              className={cn(
                'flex h-full w-full items-center justify-center gap-1.5 rounded-[16px] bg-card px-1 py-2 text-xs font-semibold shadow-elev-1 transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring aria-[current=true]:bg-secondary aria-[current=true]:text-secondary-foreground sm:text-sm',
                short ? 'px-3 text-sm' : 'max-sm:flex-col',
              )}
            >
              <LevelBox
                course={d.course}
                level={groupLevel(group)}
                name={null}
                className="bg-transparent ring-0"
              />
              <span className="wrap-anywhere">{groupName(group)}</span>
              {short && <CaretRightIcon className="ml-auto size-4 shrink-0" aria-hidden="true" />}
            </button>
          </li>
        )
      })}
    </ul>
  )
}

export function ChartDifficulties({
  groups,
  selectedRef,
  onChoose,
  chosen,
  rated,
  showRecord,
  className,
}: DifficultyListProps & {
  selectedRef: Ref<HTMLButtonElement>
  rated: boolean
  showRecord: boolean
  className?: string
}) {
  const { t } = useTranslation()
  return (
    <section
      aria-labelledby="chart-difficulties-heading"
      className={cn(
        '@container min-w-0 rounded-[24px] bg-card p-4 shadow-elev-1 sm:p-5',
        className,
      )}
    >
      <div className="mb-3 flex items-baseline justify-between gap-2">
        <h2 id="chart-difficulties-heading" className="text-lg font-extrabold">
          {t('messages.chartDifficulty')}
        </h2>
        {rated && <span className="text-xs text-muted-foreground">{t('constants.main')}</span>}
      </div>
      <ul className="-mx-2 space-y-1" data-testid="detail-difficulties">
        {groups.map((group) => {
          const split = group.sides.length > 1
          const sameLevel = group.sides.every((d) => d.level === group.sides[0].level)
          return (
            <li key={group.base} className="flex items-stretch gap-1">
              {split && (
                <span className="flex w-[28%] shrink-0 flex-col items-center justify-center gap-1 text-xs font-bold wrap-anywhere @min-[20rem]:flex-row @min-[20rem]:justify-start @min-[20rem]:gap-2 @min-[20rem]:pl-2">
                  <LevelBox
                    course={group.base}
                    level={groupLevel(group)}
                    name={null}
                    className="bg-card"
                  />
                  {blockName(group.base)}
                </span>
              )}
              {group.sides.map((d) => (
                <BlockButton
                  key={slotKey(d)}
                  ref={d === chosen ? selectedRef : undefined}
                  difficulty={d}
                  selected={d === chosen}
                  split={split}
                  showLevel={!sameLevel}
                  rated={rated}
                  onChoose={onChoose}
                />
              ))}
            </li>
          )
        })}
      </ul>
      {showRecord && <MyRecord difficulty={chosen} />}
    </section>
  )
}

function BlockButton({
  ref,
  difficulty: d,
  selected,
  split,
  showLevel,
  rated,
  onChoose,
}: {
  ref?: Ref<HTMLButtonElement>
  difficulty: Difficulty
  selected: boolean
  split: boolean
  showLevel: boolean
  rated: boolean
  onChoose: (course: string) => void
}) {
  const { t } = useTranslation()
  const route = defaultConstants(d)
  return (
    <button
      ref={ref}
      type="button"
      aria-pressed={selected}
      onClick={() => onChoose(slotKey(d))}
      className={cn(
        'flex min-h-11 min-w-0 flex-1 scroll-mt-24 items-center rounded-[14px] text-sm transition-colors outline-none hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring aria-pressed:bg-secondary aria-pressed:text-secondary-foreground',
        split
          ? 'flex-col justify-center gap-0.5 bg-surface-low px-1 py-2 aria-pressed:ring-1 aria-pressed:ring-primary aria-pressed:ring-inset'
          : 'gap-3 px-2 py-1.5 text-left',
      )}
    >
      {!split && <LevelBox course={d.course} level={d.level} name={null} className="bg-card" />}
      <span className={split ? 'max-w-full text-xs' : 'min-w-0 flex-1'}>
        <span
          className={cn(
            'flex flex-wrap items-center gap-1.5 font-bold wrap-anywhere',
            split && 'justify-center gap-1',
          )}
        >
          {split ? (
            <>
              <span className="sr-only">
                {blockName(d)} ★{d.level}
              </span>
              <span aria-hidden="true">
                {sideName(d.side)}
                {showLevel && ` ★${d.level}`}
              </span>
            </>
          ) : (
            blockName(d)
          )}
          {d.branching && (
            <GitBranchIcon className="size-4" aria-label={t('messages.hasBranching')} />
          )}
          {selected && !split && (
            <CheckIcon weight="bold" className="size-4 text-primary" aria-hidden="true" />
          )}
        </span>
        {d.maker && (
          <span className="mt-0.5 flex items-center gap-1 text-xs text-muted-foreground">
            <PencilSimpleLineIcon
              className="size-3.5 shrink-0"
              aria-label={t('messages.chartCreator')}
            />
            <span className="truncate" title={d.maker}>
              {d.maker}
            </span>
          </span>
        )}
      </span>
      {rated && (
        <span className="shrink-0 font-bold tabular-nums">
          <span className="sr-only">{t('constants.main')} </span>
          {route ? formatConstant(route.mainConstant) : '—'}
        </span>
      )}
    </button>
  )
}
