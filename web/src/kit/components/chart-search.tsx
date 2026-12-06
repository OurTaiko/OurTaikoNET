import { useTranslation } from 'react-i18next'
import { useId, useState } from 'react'
import type { ComponentProps, ReactNode } from 'react'
import {
  CaretDownIcon,
  ConfettiIcon,
  FunnelIcon,
  HashIcon,
  SortDescendingIcon,
} from '@phosphor-icons/react'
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
// A row of chips: one line that scrolls sideways (no bar drawn) on a phone, wrapping from sm up.
const chipRowClassName =
  '-mx-1 flex items-center gap-2 overflow-x-auto px-1 py-1 [scrollbar-width:none] sm:flex-wrap sm:overflow-visible [&::-webkit-scrollbar]:hidden'

/** Whether a chip with this count is offered: one no chart has is not, unless it is the choice. */
const offered = (count: number | undefined, chosen: boolean) => chosen || count !== 0

/**
 * The chart list's search: keyword, the site's orders and category chips with their chart counts
 * on show; tags, events, course, star level and whatever filters the site adds as children are
 * behind the filters button, which counts those in use.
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
  // Every filter but the order and the category (both always on show), the site's own included.
  const more = Object.entries(filters).filter(
    ([key, value]) => key !== 'order' && key !== 'category' && value,
  ).length
  // Open from the start when the address already filters by one of them.
  const [open, setOpen] = useState(more > 0)
  const panel = useId()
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
        <button
          type="button"
          aria-expanded={open}
          aria-controls={panel}
          className={cn(chipClassName, 'h-9 justify-center bg-background/70 hover:bg-muted')}
          onClick={() => setOpen(!open)}
        >
          <FunnelIcon aria-hidden="true" className="size-4 text-muted-foreground" />
          {t('messages.moreFilters')}
          {more > 0 && (
            <span className="rounded-full bg-foreground px-1.5 text-xs tabular-nums text-background">
              {more}
            </span>
          )}
          <CaretDownIcon
            aria-hidden="true"
            className={cn('size-3.5 transition-transform', open && 'rotate-180')}
          />
        </button>
      </div>
      <ul aria-label={t('messages.categories')} className={chipRowClassName}>
        {[{ id: '', title: t('messages.allCategories'), chartCount }, ...(categories ?? [])]
          .filter(
            (category) =>
              !category.id ||
              offered(counts ? category.chartCount : undefined, filters.category === category.id),
          )
          .map((category) => (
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
          ))}
      </ul>
      <div id={panel} hidden={!open} className="flex flex-col gap-3">
        {/* One tag at a time, as with the categories; no row while there is no official tag. */}
        {officialTags.length > 0 && (
          <ul aria-label={t('tags.heading')} className={chipRowClassName}>
            <li>
              <FilterChip active={!filters.tag} data-tag="" onClick={() => onChange({ tag: '' })}>
                {t('tags.anyTag')}
              </FilterChip>
            </li>
            {officialTags
              .filter((tag) => offered(counts ? tag.chartCount : undefined, filters.tag === tag.id))
              .map((tag) => (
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
          <ul aria-label={t('events.heading')} className={chipRowClassName}>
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
    </div>
  )
}
