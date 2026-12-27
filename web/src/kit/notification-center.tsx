import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { keepPreviousData, queryOptions, useQueries, useQuery } from '@tanstack/react-query'
import type { ReactNode, RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowBendUpLeftIcon,
  ArrowFatUpIcon,
  BellSimpleIcon,
  ChatCircleIcon,
  GearSixIcon,
  ShieldWarningIcon,
  UploadSimpleIcon,
  WarningIcon,
  XIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from './api/client'
import { SITE_API_ROOT, sourceApi } from './api/config'
import { withQuery } from './api/endpoints'
import { errorCodeMessage } from './api/error-message'
import type { AppNotification, NotificationPage, NotificationSetting } from './api/types'
import { Button } from './components/ui/button'
import { Checkbox } from './components/ui/checkbox'
import { Skeleton } from './components/ui/skeleton'
import { useChartTitle } from './chart-name'
import { isRemovalReason } from './removal-reasons'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from './components/ui/dialog'
import { SourceTag } from './components/source-tag'
import { UserAvatar } from './components/user-avatar'
import { RelativeTime, commentPath, danCommentPath } from './comments'
import { danTitle } from './dan-title'
import { cn } from './lib/utils'
import { queryClient } from './query/client'
import { Notice } from './notifications'
import { useNotification } from './notification-context'
import { useSession, type Account } from './session'
import { visit } from './navigation'
import { sources } from './source'
import type { SourceId } from './source'

// The site's own notices: one chat among the player's chats, 系统通知 (./chat-center). Each
// source keeps the notices of its songs, and the site those of what belongs to no source (the
// 段位 courses), so the chat and its count ask them all and put the answers together; a notice
// remembers which keeper it came from, and everything done to it goes back there.
type Keeper = SourceId | ''
export type Sourced = AppNotification & { source: Keeper }
const keepers: Keeper[] = [...sources.map((source) => source.id), '']
const mine = (keeper: Keeper) => `${keeper ? sourceApi(keeper) : SITE_API_ROOT}/me`
const one = (n: Sourced) => `${mine(n.source)}/notifications/${encodeURIComponent(n.id)}`
const addresses = {
  list: (source: Keeper, query: { filter: 'all' | 'unread'; page: number }) =>
    withQuery(`${mine(source)}/notifications`, query),
  unread: (source: Keeper) => `${mine(source)}/notifications/unread`,
  read: (source: Keeper) => `${mine(source)}/notifications/read`,
  one,
  respond: (n: Sourced) => `${one(n)}/respond`,
  settings: (source: Keeper) => `${mine(source)}/notification-settings`,
}
const when = (n: AppNotification) => Date.parse(n.createdAt)
const newestFirst = (a: AppNotification, b: AppNotification) => when(b) - when(a)

const noticeCountKey = ['notices', 'unread'] as const
// Any change to read state anywhere refreshes the bell's count.
export const announceChange = () => void queryClient.invalidateQueries({ queryKey: noticeCountKey })

/** Goes to a page of a source, or of none (''). */
export const useGo = () => (area: SourceId | '', path: string) =>
  visit(`${area && `/${area}`}${path}`)

/** What a notice says; null while the song it names is being read. */
export function useNotificationText(n: Sourced): string | null {
  const { t, i18n } = useTranslation()
  // A source's notices are about its songs; the site's name one only with the source it is of.
  const song = useChartTitle(n.source || n.data.source || 'fanmade', n.chart?.id ?? n.data.chartId)
  if (song === null) return null
  const text = () => {
    const actor = n.actor?.nickname || t('messages.unknownMember')
    // Comment notices name the song or the course the thread is on.
    const dan = n.dan ? danTitle(n.dan.title, i18n.resolvedLanguage) : ''
    const chart = song || dan
    const count = n.data.upvotes ?? 0
    switch (n.kind) {
      case 'chart_collaboration':
        return t('collaboration.notice', { actor, chart })
      case 'comment_reply':
        return t('notificationCenter.text.comment_reply', { actor, chart })
      case 'chart_comment':
        return t('notificationCenter.text.chart_comment', { actor, chart })
      case 'followed_chart':
        return t('notificationCenter.text.followed_chart', { actor, chart })
      case 'chart_upvotes':
        return t('notificationCenter.text.chart_upvotes', { chart, count })
      case 'dan_comment':
        return t('notificationCenter.text.dan_comment', { actor, chart })
      case 'dan_upvotes':
        return t('notificationCenter.text.dan_upvotes', { chart, count })
      case 'comment_upvotes':
        return t('notificationCenter.text.comment_upvotes', { chart, count })
      case 'comment_removed':
        return t('notificationCenter.text.comment_removed', { chart })
      case 'chart_removed': {
        const title = n.data.title ?? ''
        const reason = isRemovalReason(n.data.reason)
          ? t(`notificationCenter.removalReason.${n.data.reason}`)
          : t('notificationCenter.removalReason.other')
        return n.data.note
          ? t('notificationCenter.text.chart_removed_note', { title, reason, note: n.data.note })
          : t('notificationCenter.text.chart_removed', { title, reason })
      }
      case 'playlist_removed':
        return t('notificationCenter.text.playlist_removed', { name: n.data.name ?? '' })
      case 'dan_change_result':
        return n.data.approved
          ? t('notificationCenter.text.dan_change_approved', { actor, chart })
          : t('notificationCenter.text.dan_change_returned', {
              actor,
              chart,
              reply: n.data.reply ?? '',
            })
      case 'dan_chart_changed':
        return t('notificationCenter.text.dan_chart_changed', { dan, n: n.data.song ?? 1, song })
      case 'upload_result': {
        const title = n.data.title || chart
        if (n.data.status === 'failed')
          return t('notificationCenter.text.upload_failed', {
            title,
            reason: errorCodeMessage(n.data.code ?? ''),
          })
        const updated = n.data.status === 'updated'
        const skipped = (n.data.failedFiles ?? []).map(({ file, code }) =>
          t('notificationCenter.text.upload_skipped_file', {
            file:
              file === 'cover'
                ? t('notificationCenter.file.cover')
                : file === 'movie'
                  ? t('notificationCenter.file.movie')
                  : file,
            reason: errorCodeMessage(code),
          }),
        )
        if (!skipped.length)
          return t(`notificationCenter.text.${updated ? 'upload_updated' : 'upload_published'}`, {
            title,
          })
        return t(
          `notificationCenter.text.${updated ? 'upload_updated_partial' : 'upload_published_partial'}`,
          { title, files: new Intl.ListFormat(i18n.resolvedLanguage).format(skipped) },
        )
      }
      default:
        return t('notificationCenter.text.unknown')
    }
  }
  return text()
}

/** The page a notice is about, inside its source; null when it has none. */
export function target(n: AppNotification) {
  if (n.kind === 'chart_collaboration' && n.data.status === 'pending') return null
  if (n.chart && n.comment) return commentPath(n.chart.id, n.comment.id)
  if (n.chart) return `/charts/${encodeURIComponent(n.chart.id)}`
  if (n.dan && n.comment) return danCommentPath(n.dan.id, n.comment.id)
  if (n.dan) return `/dans/${encodeURIComponent(n.dan.id)}`
  return null
}

const kindIcons: Record<string, ReactNode> = {
  comment_reply: <ArrowBendUpLeftIcon />,
  chart_comment: <ChatCircleIcon />,
  chart_upvotes: <ArrowFatUpIcon weight="fill" className="text-don" />,
  dan_comment: <ChatCircleIcon />,
  dan_upvotes: <ArrowFatUpIcon weight="fill" className="text-don" />,
  comment_upvotes: <ArrowFatUpIcon weight="fill" className="text-don" />,
  comment_removed: <ShieldWarningIcon className="text-destructive" />,
  upload_result: <UploadSimpleIcon />,
  chart_removed: <ShieldWarningIcon className="text-destructive" />,
  playlist_removed: <ShieldWarningIcon className="text-destructive" />,
  dan_change_result: <ShieldWarningIcon />,
  dan_chart_changed: <WarningIcon />,
}

export function NotificationIcon({ n }: { n: AppNotification }) {
  if (n.actor)
    return (
      <span className="relative shrink-0">
        <UserAvatar
          nickname={n.actor.nickname || '?'}
          avatarPath={n.actor.avatarPath}
          className="size-9"
        />
        <span className="absolute -right-1 -bottom-1 flex size-5 items-center justify-center rounded-full bg-background border border-border [&_svg]:size-3">
          {kindIcons[n.kind] ?? <BellSimpleIcon />}
        </span>
      </span>
    )
  return (
    <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-muted [&_svg]:size-4">
      {kindIcons[n.kind] ?? <BellSimpleIcon />}
    </span>
  )
}

export function NotificationContent({ n }: { n: Sourced }) {
  const text = useNotificationText(n)
  return (
    <span className="min-w-0 flex-1 space-y-1">
      {text === null ? (
        <Skeleton className="block h-5 w-3/4" />
      ) : (
        <span className={cn('block text-sm leading-snug', !n.read && 'font-medium')}>{text}</span>
      )}
      {n.comment?.excerpt && (
        <span className="line-clamp-2 block text-sm text-muted-foreground wrap-anywhere">
          {n.comment.excerpt}
        </span>
      )}
      <span className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        {n.source && <SourceTag source={n.source} />}
        <RelativeTime value={n.createdAt} />
      </span>
    </span>
  )
}

/** Marks everything read, wherever it is kept. */
export const markAllRead = (csrf: string) =>
  Promise.all(keepers.map((source) => api(addresses.read(source), jsonRequest('POST', {}, csrf))))

type Loaded = { items: Sourced[]; total: number; unread: number; more: boolean }
/** A keeper's notices, its first `depth` pages. */
async function loadSource(
  source: Keeper,
  filter: 'all' | 'unread',
  depth: number,
  signal?: AbortSignal,
): Promise<Loaded> {
  const page = (number: number) =>
    api<NotificationPage>(addresses.list(source, { filter, page: number }), { signal })
  const first = await page(1)
  const pages = Math.min(depth, Math.max(1, Math.ceil(first.total / first.pageSize)))
  const rest = await Promise.all(Array.from({ length: pages - 1 }, (_, i) => page(i + 2)))
  return {
    items: [first, ...rest].flatMap((p) => p.items).map((n) => ({ ...n, source })),
    total: first.total,
    unread: first.unread,
    more: pages * first.pageSize < first.total,
  }
}

/**
 * Every keeper's notices as one list, newest first. One with more to load has shown
 * everything down to its oldest loaded notice, so the others' older ones wait until it has
 * loaded further: the list never gets a notice inserted above ones already read.
 */
function merge(loaded: Loaded[]) {
  const limits = loaded.filter((l) => l.more && l.items.length).map((l) => when(l.items.at(-1)!))
  const limit = limits.length ? Math.max(...limits) : -Infinity
  return loaded
    .flatMap((l) => l.items)
    .filter((n) => when(n) >= limit)
    .sort(newestFirst)
}

const settingLabels = {
  comment_reply: 'notificationCenter.settings.comment_reply',
  chart_comment: 'notificationCenter.settings.chart_comment',
  chart_upvotes: 'notificationCenter.settings.chart_upvotes',
  dan_comment: 'notificationCenter.settings.dan_comment',
  dan_upvotes: 'notificationCenter.settings.dan_upvotes',
  comment_upvotes: 'notificationCenter.settings.comment_upvotes',
  comment_removed: 'notificationCenter.settings.comment_removed',
  followed_chart: 'notificationCenter.settings.followed_chart',
  dan_chart_changed: 'notificationCenter.settings.dan_chart_changed',
} as const

type Setting = NotificationSetting & { keepers: Keeper[] }
/**
 * What to be told about. The choice is one for the whole site: a kind is written to every keeper
 * that tells of it, and counts as on only while they all have it on. `answers` are the keepers',
 * in their order.
 */
export function together(answers: { items: NotificationSetting[] }[]): Setting[] {
  const settings = new Map<string, Setting>()
  answers.forEach(({ items }, i) => {
    for (const { kind, enabled } of items) {
      const known = settings.get(kind)
      settings.set(kind, {
        kind,
        enabled: enabled && (known?.enabled ?? true),
        keepers: [...(known?.keepers ?? []), keepers[i]],
      })
    }
  })
  return [...settings.values()]
}
const settingsQuery = queryOptions({
  queryKey: ['notices', 'settings'],
  queryFn: async ({ signal }) =>
    together(
      await Promise.all(
        keepers.map((keeper) =>
          api<{ items: NotificationSetting[] }>(addresses.settings(keeper), { signal }),
        ),
      ),
    ),
})

function NotificationSettings() {
  const { t } = useTranslation()
  const { user, csrfToken } = useSession<Account>()
  const { notify } = useNotification()
  const { data, error } = useQuery(settingsQuery)
  // Only the site's administrator saves formal packs, and is told of their charts.
  const items = data?.filter((s) => s.kind !== 'dan_chart_changed' || user?.siteAdmin)
  const toggle = async ({ kind, keepers: told }: Setting, enabled: boolean) => {
    // An answer asked for before this choice would put the box back.
    await queryClient.cancelQueries({ queryKey: settingsQuery.queryKey })
    const previous = queryClient.getQueryData(settingsQuery.queryKey)
    queryClient.setQueryData(settingsQuery.queryKey, (current) =>
      current?.map((s) => (s.kind === kind ? { ...s, enabled } : s)),
    )
    try {
      await Promise.all(
        told.map((keeper) =>
          api(addresses.settings(keeper), jsonRequest('PUT', { [kind]: enabled }, csrfToken)),
        ),
      )
    } catch (e) {
      queryClient.setQueryData(settingsQuery.queryKey, previous)
      notify((e as Error).message, 'error')
    }
  }
  return (
    <div>
      {error && !items ? (
        <Notice>{error.message}</Notice>
      ) : !items ? (
        <Skeleton className="h-40 rounded-xl" />
      ) : (
        <ul className="space-y-3">
          {items.map((s) => (
            <li key={s.kind}>
              <label className="flex cursor-pointer items-center gap-3 text-sm">
                <Checkbox
                  checked={s.enabled}
                  onCheckedChange={(checked) => void toggle(s, checked === true)}
                />
                {s.kind in settingLabels
                  ? t(settingLabels[s.kind as keyof typeof settingLabels])
                  : s.kind}
              </label>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/**
 * How many of the site's notices are unread, over every keeper: read again every minute while
 * the page is shown, when the window comes back, and whenever read state changes anywhere on the
 * page. A keeper that does not answer keeps the count it last gave.
 */
export function useNoticeCount() {
  const { user } = useSession()
  return useQueries({
    queries: keepers.map((source) => ({
      queryKey: [...noticeCountKey, source],
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        api<{ count: number }>(addresses.unread(source), { signal }),
      enabled: !!user,
      refetchInterval: 60_000,
    })),
    combine: (answers) => answers.reduce((total, answer) => total + (answer.data?.count ?? 0), 0),
  })
}

/**
 * The latest notice of any keeper; null when there is none, no data when unknown. Read again
 * whenever the count of unread notices changes, and each time something that shows it opens.
 */
export const latestNoticeQuery = (count: number) =>
  queryOptions({
    queryKey: ['notices', 'latest', count],
    queryFn: async ({ signal }): Promise<Sourced | null> => {
      const answers = await Promise.all(
        keepers.map((source) => loadSource(source, 'all', 1, signal).catch(() => null)),
      )
      const loaded = answers.flatMap((answer) => answer ?? [])
      if (!loaded.length) throw new Error('NOTICES_UNAVAILABLE')
      return loaded.flatMap((l) => l.items).sort(newestFirst)[0] ?? null
    },
    staleTime: 0,
    retry: false,
    placeholderData: keepPreviousData,
  })

// Opening the chat reads the notices, so each opening asks again and nothing is kept for the next:
// a kept answer would show as new what has been read since. How many pages is part of the question.
const noticeListQuery = (depth: number) =>
  queryOptions({
    queryKey: ['notices', 'list', depth],
    queryFn: async ({ signal }) => {
      // What one keeper gives is shown even when another does not answer.
      const answers = await Promise.allSettled(
        keepers.map((source) => loadSource(source, 'all', depth, signal)),
      )
      const failed = answers.find((answer) => answer.status === 'rejected')
      return {
        loaded: answers.flatMap((answer) => (answer.status === 'fulfilled' ? answer.value : [])),
        failed: failed ? (failed.reason as Error).message : '',
      }
    },
    staleTime: 0,
    gcTime: 0,
    placeholderData: keepPreviousData,
  })

/** A notice in a line, for the list of chats. */
export function NoticeLine({ n }: { n: Sourced }) {
  return <>{useNotificationText(n) ?? ''}</>
}

/**
 * Keeps a list that grows at both ends where the reader left it: older items put above keep
 * the view still, and newer ones put below are followed while the reader is at the bottom.
 * Call the returned function on scroll.
 */
export function useChatScroll(
  ref: RefObject<HTMLElement | null>,
  first: string | number | undefined,
  count: number,
) {
  const fromBottom = useRef(0)
  const lastFirst = useRef(first)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    if (!count) {
      fromBottom.current = 0
      lastFirst.current = undefined
      return
    }
    const above = lastFirst.current !== undefined && first !== lastFirst.current
    lastFirst.current = first
    if (above || fromBottom.current < 48)
      el.scrollTop = el.scrollHeight - el.clientHeight - (above ? fromBottom.current : 0)
  }, [ref, first, count])
  return () => {
    const el = ref.current
    if (el) fromBottom.current = el.scrollHeight - el.clientHeight - el.scrollTop
  }
}

/**
 * The site's own notices, shown as a chat: oldest at the top, the newest at the bottom.
 * Opening it reads them all, as opening a chat does; those that were new are marked so while
 * it stays open. The notices are kept apart (see Keeper); this asks them all and puts them together.
 */
export function SystemChat({ header }: { header: ReactNode }) {
  const { t } = useTranslation()
  const { csrfToken } = useSession()
  const { notify } = useNotification()
  const go = useGo()
  const count = useNoticeCount()
  // How many pages of each keeper are loaded.
  const [depth, setDepth] = useState(1)
  const { data: answer, isFetching: busy, refetch } = useQuery(noticeListQuery(depth))
  const data = answer?.loaded ?? null
  const error = busy ? '' : (answer?.failed ?? '')
  const [responding, setResponding] = useState<string | null>(null)
  const [settings, setSettings] = useState(false)
  // Notices that were unread when they were first shown here.
  const [fresh, setFresh] = useState<ReadonlySet<string>>(() => new Set())
  const scroller = useRef<HTMLDivElement>(null)
  // What has come is on screen, and so has been read.
  useEffect(() => {
    if (!answer) return
    const unread = answer.loaded.flatMap((l) => l.items).filter((n) => !n.read)
    if (unread.length)
      setFresh((seen) => new Set([...seen, ...unread.map((n) => `${n.source}/${n.id}`)]))
    if (answer.loaded.some((l) => l.unread))
      void markAllRead(csrfToken)
        .then(announceChange)
        .catch(() => {})
  }, [answer, csrfToken])
  // New notices arrive by the count: read them as they come.
  const seenCount = useRef(count)
  useEffect(() => {
    if (count > seenCount.current) void refetch()
    seenCount.current = count
  }, [count, refetch])
  const items = data ? merge(data).reverse() : []
  const key = (n: Sourced) => `${n.source}/${n.id}`
  const onScroll = useChatScroll(scroller, items[0] && key(items[0]), items.length)
  const more = !!data?.some((l) => l.more)
  const run = async (request: Promise<unknown>) => {
    try {
      await request
      announceChange()
      void refetch()
    } catch (e) {
      notify((e as Error).message, 'error')
    }
  }
  const respond = async (n: Sourced, accept: boolean) => {
    setResponding(n.id)
    try {
      await run(api(addresses.respond(n), jsonRequest('POST', { accept }, csrfToken)))
    } finally {
      setResponding(null)
    }
  }
  return (
    <>
      <div className="flex items-center gap-2 border-b px-3 py-2">
        {header}
        <Button
          variant="ghost"
          size="icon"
          aria-label={t('notificationCenter.settingsTitle')}
          title={t('notificationCenter.settingsTitle')}
          onClick={() => setSettings(true)}
        >
          <GearSixIcon className="size-5" />
        </Button>
      </div>
      <div
        ref={scroller}
        onScroll={onScroll}
        className="min-h-0 flex-1 space-y-3 overflow-y-auto px-3 py-4 sm:px-5"
        data-testid="inbox"
      >
        {more && (
          <div className="flex justify-center">
            <Button
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={() => setDepth((n) => n + 1)}
            >
              {t('notificationCenter.more')}
            </Button>
          </div>
        )}
        {error && (
          <div className="flex flex-col items-start gap-3">
            <Notice>{error}</Notice>
            <Button variant="outline" onClick={() => void refetch()}>
              {t('messages.retry')}
            </Button>
          </div>
        )}
        {!data ? (
          !error && (
            <div className="space-y-3" role="status" aria-label={t('notificationCenter.loading')}>
              <Skeleton className="h-20 w-3/4 rounded-[20px]" />
              <Skeleton className="h-20 w-2/3 rounded-[20px]" />
            </div>
          )
        ) : items.length === 0 ? (
          !error && (
            <p className="py-12 text-center text-sm text-muted-foreground">
              {t('notificationCenter.empty')}
            </p>
          )
        ) : (
          <ul className="space-y-3">
            {items.map((n) => {
              const to = target(n)
              const isNew = fresh.has(key(n))
              return (
                <li key={key(n)} data-source={n.source} className="flex items-end gap-2">
                  <div
                    className={cn(
                      'group/notice relative flex max-w-[min(36rem,92%)] flex-wrap items-start gap-2 rounded-[20px] rounded-bl-md bg-muted p-3',
                      isNew && 'ring-2 ring-link/40',
                    )}
                  >
                    <button
                      type="button"
                      disabled={!to}
                      className="flex min-w-0 flex-1 items-start gap-3 rounded-xl text-left outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default"
                      onClick={() => to && go(n.source, to)}
                    >
                      <NotificationIcon n={n} />
                      <NotificationContent n={n} />
                    </button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="shrink-0 opacity-60 hover:opacity-100 focus-visible:opacity-100"
                      disabled={n.kind === 'chart_collaboration' && n.data.status === 'pending'}
                      aria-label={t('notificationCenter.dismiss')}
                      title={t('notificationCenter.dismiss')}
                      onClick={() =>
                        void run(api(addresses.one(n), jsonRequest('DELETE', {}, csrfToken)))
                      }
                    >
                      <XIcon />
                    </Button>
                    {n.kind === 'chart_collaboration' && (
                      <div
                        className="flex w-full flex-wrap items-center gap-2 pl-12 text-sm"
                        role="status"
                      >
                        {n.data.status === 'pending' ? (
                          <>
                            <p className="w-full text-muted-foreground">
                              {t('collaboration.permissions')}
                            </p>
                            <Button
                              size="sm"
                              disabled={responding !== null}
                              onClick={() => void respond(n, true)}
                            >
                              {t('collaboration.accept')}
                            </Button>
                            <Button
                              size="sm"
                              variant="outline"
                              disabled={responding !== null}
                              onClick={() => void respond(n, false)}
                            >
                              {t('collaboration.decline')}
                            </Button>
                          </>
                        ) : (
                          t(
                            n.data.status === 'accepted'
                              ? 'collaboration.accepted'
                              : n.data.status === 'revoked'
                                ? 'collaboration.revoked'
                                : 'collaboration.declined',
                          )
                        )}
                      </div>
                    )}
                    {isNew && (
                      <span className="absolute -top-1 -right-1 size-2.5 rounded-full bg-link">
                        <span className="sr-only">{t('notificationCenter.unread')}</span>
                      </span>
                    )}
                  </div>
                </li>
              )
            })}
          </ul>
        )}
      </div>
      <p className="border-t px-4 py-3 text-center text-xs text-muted-foreground">
        {t('chat.systemReadOnly')}
      </p>
      <Dialog open={settings} onOpenChange={setSettings}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('notificationCenter.settingsTitle')}</DialogTitle>
          </DialogHeader>
          <NotificationSettings />
        </DialogContent>
      </Dialog>
    </>
  )
}
