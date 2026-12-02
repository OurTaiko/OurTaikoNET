import { useTranslation } from 'react-i18next'
import type { ComponentProps, ReactNode } from 'react'
import { ConfettiIcon, HashIcon, SortDescendingIcon } from '@phosphor-icons/react'
import { ChoiceSelect } from './choice-select'
import { SearchInput } from './search-input'
import { categoryName, useCategories } from '../categories'
import { tagName, useTags } from '../tags'
import { useEvents } from '../events'
import { cn } from '../lib/utils'
import { categoryColor } from '../category-colors'

export const filterCourses = ['Easy', 'Normal', 'Hard', 'Oni', 'Edit'] as const
/** The chart list's filters both sites have; '' is no filter (and the newest first). */
export type ChartFilters = {
  order: string
  category: string
  tag: string
  /** The event (SiteEvent id) the charts were entered in. */
  event: string
  course: string
  level: string
}

/** The shared filters as the address has them, values the API would refuse dropped. */
export function readChartFilters(params: URLSearchParams, orders: readonly string[]): ChartFilters {
  const order = params.get('order') || ''
  const course = params.get('course') || ''
  const level = Number(params.get('level'))
  return {
    order: orders.includes(order) ? order : '',
    category: params.get('category') || '',
    tag: params.get('tag') || '',
    event: params.get('event') || '',
    course: (filterCourses as readonly string[]).includes(course) ? course : '',
    level: Number.isInteger(level) && level >= 1 && level <= 10 ? String(level) : '',
  }
}

/** A filter's choice as a chip of the rows under the search box, with its charts counted. */
function FilterChip({
  active,
  count,
  children,
  ...props
}: ComponentProps<'button'> & { active: boolean; count?: number }) {
  return (
    <button
      type="button"
      aria-pressed={active}
      className={cn(
        chipClassName,
        active
          ? 'border-foreground bg-foreground text-background'
          : 'bg-background/70 text-foreground hover:bg-muted',
      )}
      {...props}
    >
      {children}
      {count !== undefined && (
        <span className={cn('text-xs tabular-nums', !active && 'text-muted-foreground')}>
          {count}
        </span>
      )}
    </button>
  )
}

const chipClassName =
  'inline-flex h-8 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border px-3 text-sm transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring'
/**
 * The chart list's search: keyword, the site's orders, category chips with their chart counts,
 * course and star level, then whatever filters the site adds as children.
 */
export function ChartSearch({
  query,
  filters,
  orders,
  orderLabels,
  placeholder,
  onSearch,
  onPendingChange,
  onChange,
  counts = true,
  children,
}: {
  query: string
  filters: ChartFilters
  orders: readonly string[]
  /** Each order's name; '' is the default (newest) order. */
  orderLabels: Record<string, string>
  placeholder?: string
  onSearch: (query: string) => void
  onPendingChange: (pending: boolean) => void
  onChange: (values: Record<string, string>) => void
  /** The chips' chart counts are the whole catalogue's: off for a user's own list. */
  counts?: boolean
  children?: ReactNode
}) {
  const { t, i18n } = useTranslation()
  const { items: categories, chartCount } = useCategories()
  const { items: tags } = useTags()
  // Only official tags filter the list.
  const officialTags = (tags ?? []).filter((tag) => tag.status === 'official')
  const { events } = useEvents()
  const courseLabels: Record<string, string> = {
    Easy: t('messages.easy'),
    Normal: t('messages.normal'),
    Hard: t('messages.hard'),
    Oni: t('messages.oni'),
    Edit: t('messages.uraOni'),
  }
  return (
    <div
      role="search"
      aria-label={t('messages.searchAndFilterCharts')}
      className="flex flex-col gap-3"
    >
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
        <SearchInput
          value={query}
          onSearch={onSearch}
          onPendingChange={onPendingChange}
          placeholder={placeholder}
        />
        <div className="shrink-0 [&_[data-slot=select-trigger]]:w-full sm:[&_[data-slot=select-trigger]]:w-auto">
          <ChoiceSelect
            label={t('messages.searchOrder')}
            value={filters.order}
            prefix={
              <SortDescendingIcon aria-hidden="true" className="size-4 text-muted-foreground" />
            }
            items={(['', ...orders] as const).map((value) => ({
              value,
              label: orderLabels[value],
            }))}
            onValueChange={(value) => onChange({ order: value })}
          />
        </div>
      </div>
      <ul
        aria-label={t('messages.categories')}
        className="-mx-1 flex items-center gap-2 overflow-x-auto px-1 py-1"
      >
        {[{ id: '', title: t('messages.allCategories'), chartCount }, ...(categories ?? [])].map(
          (category) => (
            <li key={category.id}>
              <FilterChip
                active={filters.category === category.id}
                count={counts ? category.chartCount : undefined}
                data-category={category.id}
                onClick={() => onChange({ category: category.id })}
              >
                {categoryColor(category.id) && (
                  <span
                    aria-hidden="true"
                    className="size-2.5 shrink-0 rounded-full"
                    style={{ background: categoryColor(category.id) }}
                  />
                )}
                {category.id ? categoryName(category) : category.title}
              </FilterChip>
            </li>
          ),
        )}
      </ul>
      {/* One tag at a time, as with the categories; no row while there is no official tag. */}
      {officialTags.length > 0 && (
        <ul
          aria-label={t('tags.heading')}
          className="-mx-1 flex items-center gap-2 overflow-x-auto px-1 py-1"
        >
          <li>
            <FilterChip active={!filters.tag} data-tag="" onClick={() => onChange({ tag: '' })}>
              {t('tags.anyTag')}
            </FilterChip>
          </li>
          {officialTags.map((tag) => (
            <li key={tag.id}>
              <FilterChip
                active={filters.tag === tag.id}
                count={counts ? tag.chartCount : undefined}
                data-tag={tag.id}
                onClick={() => onChange({ tag: tag.id })}
              >
                <HashIcon aria-hidden="true" className="size-3.5 shrink-0 opacity-60" />
                {tagName(tag, i18n.language)}
              </FilterChip>
            </li>
          ))}
        </ul>
      )}
      {/* The charts entered in an event; no row on a source that has held none. */}
      {!!events?.length && (
        <ul
          aria-label={t('events.heading')}
          className="-mx-1 flex items-center gap-2 overflow-x-auto px-1 py-1"
        >
          <li>
            <FilterChip
              active={!filters.event}
              data-event=""
              onClick={() => onChange({ event: '' })}
            >
              {t('events.anyEvent')}
            </FilterChip>
          </li>
          {events.map((event) => (
            <li key={event.id}>
              <FilterChip
                active={filters.event === event.id}
                data-event={event.id}
                onClick={() => onChange({ event: event.id })}
              >
                <ConfettiIcon aria-hidden="true" className="size-3.5 shrink-0 opacity-60" />
                {event.name}
              </FilterChip>
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <ChoiceSelect
          label={t('messages.filterCourse')}
          value={filters.course}
          items={[
            { value: '', label: t('messages.anyCourse') },
            ...filterCourses.map((value) => ({ value, label: courseLabels[value] })),
          ]}
          onValueChange={(value) => onChange({ course: value })}
        />
        <ChoiceSelect
          label={t('messages.filterLevel')}
          value={filters.level}
          items={[
            { value: '', label: t('messages.anyLevel') },
            ...Array.from({ length: 10 }, (_, index) => ({
              value: String(10 - index),
              label: `★ ${10 - index}`,
            })),
          ]}
          onValueChange={(value) => onChange({ level: value })}
        />
        {children}
      </div>
    </div>
  )
}
