import { useTranslation } from 'react-i18next'
import { cn } from '../lib/utils'
import { SOURCE } from '../source'

// What a channel sets: the order and the three filters that say whose charts and how new.
const none = { order: '', recent: '', newcomer: '', following: '' }
type Setting = typeof none

/**
 * The library's channels: ways into it that need no filter to be set by hand. Each is a choice
 * of order and filters, so its address can be shared and the other filters still apply.
 */
export const libraryChannels = [
  { key: 'all', set: none },
  // The most liked of what was published within a week.
  { key: 'weekTop', set: { ...none, order: 'top', recent: 'week' } },
  { key: 'top', set: { ...none, order: 'top' } },
  // Makers with a few charts so far: the official songs have no such makers.
  { key: 'newMakers', set: { ...none, newcomer: 'yes' }, source: 'fanmade' },
  // The viewer's own follows: for someone signed in.
  { key: 'following', set: { ...none, following: 'yes' }, signedIn: true },
] as const

type Key = (typeof libraryChannels)[number]['key']

/** The channel the filters are, if they are exactly one. */
export function channelOf(filters: Setting): Key | undefined {
  return libraryChannels.find(({ set }) =>
    (Object.keys(none) as (keyof Setting)[]).every((name) => filters[name] === set[name]),
  )?.key
}

export function LibraryChannels({
  filters,
  signedIn,
  onChange,
}: {
  filters: Setting
  signedIn: boolean
  onChange: (values: Record<string, string>) => void
}) {
  const { t } = useTranslation()
  const current = channelOf(filters)
  return (
    <nav
      aria-label={t('discovery.channels.label')}
      data-testid="library-channels"
      className="-mx-1 flex gap-2 overflow-x-auto px-1 py-1 [scrollbar-width:none]"
    >
      {libraryChannels
        .filter(
          (channel) =>
            (!('source' in channel) || channel.source === SOURCE) &&
            (!('signedIn' in channel) || signedIn),
        )
        .map(({ key, set }) => (
          <button
            key={key}
            type="button"
            aria-current={current === key ? 'page' : undefined}
            onClick={() => onChange(set)}
            className={cn(
              'inline-flex h-9 shrink-0 items-center rounded-full border px-3.5 text-sm font-semibold whitespace-nowrap transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring',
              current === key
                ? 'border-foreground bg-foreground text-background'
                : 'bg-card hover:bg-muted',
            )}
          >
            {t(`discovery.channels.${key}`)}
          </button>
        ))}
    </nav>
  )
}
