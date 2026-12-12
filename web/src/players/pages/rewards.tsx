import { useState } from 'react'
import { Link, Navigate, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  ArrowCounterClockwiseIcon,
  ArrowLeftIcon,
  CheckIcon,
  GiftIcon,
  PlusIcon,
  UserPlusIcon,
  XIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type {
  RewardGrant,
  RewardHolder,
  RewardRef,
  RewardRule,
  RuleGiven,
} from '@players/api/types'
import type { Catalog } from '@players/don-catalog'
import { RewardLibrary, RewardTray } from '@players/components/reward-library'
import { RewardName, RewardPicture, useRewardLibrary } from '@players/components/reward-parts'
import { Notice } from '@players/notice'
import { refreshDonCatalog } from '@players/queries'
import { ruleText } from '@players/reward-rules'
import {
  rewardKey,
  rewardPages,
  rewardQueries,
  rewardWhat,
  rulesOf,
  type GrantAgain,
  type Reward,
} from '@players/rewards'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
import type { PublicUser } from '@sitekit/api/types'
import { UserSearch } from '@sitekit/collaborations'
import { PlayerLink } from '@sitekit/components/player-link'
import { SearchInput } from '@sitekit/components/search-input'
import { Button, buttonVariants } from '@sitekit/components/ui/button'
import { DialogClose } from '@sitekit/components/ui/dialog'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { Textarea } from '@sitekit/components/ui/textarea'
import { UserAvatar } from '@sitekit/components/user-avatar'
import type { DonPartKind } from '@sitekit/don3d'
import { cn } from '@sitekit/lib/utils'
import { Modal } from '@sitekit/notifications'
import { useNotification } from '@sitekit/notification-context'

const card = 'rounded-3xl bg-card p-5 sm:p-6'
const chip =
  'inline-flex min-h-9 items-center gap-1.5 rounded-full border px-3.5 text-sm outline-none focus-visible:ring-3 focus-visible:ring-ring/50 aria-pressed:border-transparent aria-pressed:bg-secondary aria-pressed:font-semibold aria-pressed:text-secondary-foreground'

/** A moment in the reader's own words: the day, and the time when it is of this year. */
function useWhen() {
  const { i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  return (iso: string) =>
    new Date(iso).toLocaleString(language, { dateStyle: 'medium', timeStyle: 'short' })
}

/**
 * /manage/rewards, for the title managers: everything that can be given (the titles and the
 * parts of the 3D Don) in one library, to open one item (its lock, the rules that give it by
 * themselves and who holds it) or to mark several and act on them at once; and, on its other tab,
 * what was given.
 */
export function RewardCentrePage() {
  const { t } = useTranslation()
  const session = useSession()
  const [params, setParams] = useSearchParams()
  if (session.loading) return null
  if (!session.user?.isAdmin) return <Navigate to="/" replace />
  const history = params.get('tab') === 'history'
  const tab = (name: 'library' | 'history', label: string) => (
    <button
      type="button"
      role="tab"
      aria-selected={(name === 'history') === history}
      onClick={() => setParams(name === 'history' ? { tab: 'history' } : {}, { replace: true })}
      className="min-h-11 rounded-full px-5 text-sm font-medium text-muted-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring/50 aria-selected:bg-card aria-selected:font-semibold aria-selected:text-foreground"
    >
      {label}
    </button>
  )
  return (
    <div className="space-y-5">
      <header className="flex flex-wrap items-center gap-x-6 gap-y-3">
        <h1 className="min-w-0 flex-1 basis-48 text-2xl font-extrabold tracking-tight sm:text-3xl">
          {t('shell.rewardCentre')}
        </h1>
        <div
          role="tablist"
          aria-label={t('shell.rewardCentre')}
          className="flex gap-1 rounded-full bg-accent p-1"
        >
          {tab('library', t('rewardCentre.tabs.library'))}
          {tab('history', t('rewardCentre.tabs.history'))}
        </div>
        <Link
          to={rewardPages.grant([])}
          className={cn(buttonVariants({ size: 'lg' }), 'rounded-full')}
        >
          <GiftIcon aria-hidden="true" />
          {t('rewardCentre.grant')}
        </Link>
      </header>
      {history ? <History /> : <Library />}
    </div>
  )
}

/** What is marked in the library, kept while the tab is open: it outlives a visit to another page. */
const markedStore = 'ourtaiko.rewards.marked'
const readMarked = (): string[] => {
  try {
    const kept: unknown = JSON.parse(sessionStorage.getItem(markedStore) ?? '[]')
    return Array.isArray(kept) ? kept.filter((key) => typeof key === 'string') : []
  } catch {
    return []
  }
}

function Library() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const library = useRewardLibrary()
  const [marked, setMarked] = useState(readMarked)
  const [adding, setAdding] = useState(false)
  const all = library.all
  if (!all)
    return library.error ? (
      <Notice>{library.error}</Notice>
    ) : (
      <Skeleton className="h-96 w-full rounded-3xl" />
    )
  const mark = (keys: string[]) => {
    setMarked(keys)
    sessionStorage.setItem(markedStore, JSON.stringify(keys))
  }
  const open = (key: string) => setParams(key ? { item: key } : {}, { replace: true })
  const item = all.find((reward) => reward.key === params.get('item'))
  const on = new Set(marked)
  // What is marked and still in the library, in the library's order.
  const items = all.filter((reward) => on.has(reward.key))
  return (
    <>
      <div className="flex items-start gap-5">
        <RewardLibrary
          all={all}
          catalog={library.catalog}
          open={item?.key ?? ''}
          marked={marked}
          narrow={!!item}
          onOpen={open}
          onMark={mark}
          onAdd={() => setAdding(true)}
        />
        {item && (
          <div className="min-w-0 flex-1">
            <Chosen
              key={item.key}
              item={item}
              rules={library.rules}
              catalog={library.catalog}
              marked={on.has(item.key)}
              onMark={() =>
                mark(
                  on.has(item.key) ? marked.filter((k) => k !== item.key) : [...marked, item.key],
                )
              }
              onClose={() => open('')}
            />
          </div>
        )}
      </div>
      {!item && items.length === 0 && (
        <p className="max-w-prose px-1 text-sm text-muted-foreground">{t('rewardCentre.intro')}</p>
      )}
      <RewardTray items={items} catalog={library.catalog} onClear={() => mark([])} />
      {adding && <AddPart onDismiss={() => setAdding(false)} />}
    </>
  )
}

/** A part to add: its files are in the bucket already, and the request the tool wrote is pasted. */
function AddPart({ onDismiss }: { onDismiss: () => void }) {
  const { t } = useTranslation()
  const session = useSession()
  const { busy, run } = useRun()
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const request = (() => {
    try {
      const parsed: unknown = JSON.parse(text)
      return parsed !== null && typeof parsed === 'object' ? parsed : null
    } catch {
      return null
    }
  })()
  const add = async () => {
    const failure = await run(
      async () => {
        const added = await api<{ part: DonPartKind; item: { id: number } }>(
          endpoints.adminDonItems,
          jsonRequest('POST', request, session.csrfToken),
        )
        await refreshDonCatalog()
        return added
      },
      (added) => t('donItems.addedDone', { part: t(`don.kinds.${added.part}`), id: added.item.id }),
      true,
    )
    setError(failure)
    if (!failure) onDismiss()
  }
  return (
    <Modal
      title={t('donItems.addHeading')}
      busy={busy}
      onDismiss={onDismiss}
      actions={
        <>
          <DialogClose render={<Button type="button" variant="outline" />} disabled={busy}>
            {t('titles.cancel')}
          </DialogClose>
          <Button disabled={busy || !request} onClick={() => void add()}>
            {t('donItems.addButton')}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {error && <Notice>{error}</Notice>}
        <p className="text-sm text-muted-foreground">{t('donItems.addHint')}</p>
        <Textarea
          aria-label={t('donItems.addHeading')}
          className="min-h-40 font-mono text-xs"
          spellCheck={false}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
      </div>
    </Modal>
  )
}

/** The item open: what it is, its lock, what gives it by itself, and who holds it. */
function Chosen({
  item,
  rules,
  catalog,
  marked,
  onMark,
  onClose,
}: {
  item: Reward
  rules: RewardRule[]
  catalog: Catalog | null
  marked: boolean
  onMark: () => void
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const session = useSession()
  const { busy, run } = useRun()
  const { confirm } = useNotification()
  const [giving, setGiving] = useState(false)
  const own = rulesOf(rules, item.ref)
  const holders = useQuery(rewardQueries.holders(item.ref, '', 1))
  const wearing = holders.data?.wearing ?? 0
  const part = item.ref.kind === 'don_item' ? item.ref : null
  const lock = (locked: boolean) =>
    part &&
    void run(
      () =>
        api<{ given: number }>(
          endpoints.adminDonLock(part.part, part.id),
          jsonRequest('PUT', { locked }, session.csrfToken),
        ),
      (result) =>
        locked ? t('donItems.lockedDone', { n: result.given }) : t('donItems.unlockedDone'),
    )
  const remove = async (rule: RewardRule) => {
    const yes = await confirm({
      message: t('rules.confirmDelete'),
      confirmLabel: t('rules.delete'),
      destructive: true,
    })
    if (yes)
      void run(() =>
        api(endpoints.adminRule(rule.id), jsonRequest('DELETE', {}, session.csrfToken)),
      )
  }
  const starter =
    'inline-flex min-h-9 items-center rounded-full border px-3.5 text-sm font-medium outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50'
  return (
    <section aria-label={item.name} className="flex flex-col gap-4">
      <Button variant="ghost" className="self-start lg:hidden" onClick={onClose}>
        <ArrowLeftIcon aria-hidden="true" />
        {t('rewardCentre.tabs.library')}
      </Button>
      <div className={cn(card, 'relative flex flex-col gap-5')}>
        <Button
          variant="ghost"
          size="icon"
          aria-label={t('rewardCentre.close')}
          className="absolute top-3 right-3 hidden rounded-full lg:inline-flex"
          onClick={onClose}
        >
          <XIcon aria-hidden="true" weight="bold" />
        </Button>
        <div className="flex flex-wrap items-center gap-x-5 gap-y-4 lg:pr-10">
          <RewardPicture reward={item} catalog={catalog} className="size-24 rounded-3xl" />
          <div className="min-w-0 flex-1 basis-56 space-y-1">
            <h2 className="text-2xl font-bold">{item.name}</h2>
            <p className="text-muted-foreground">{rewardWhat(t, item.ref)}</p>
            <p>
              {item.locked ? (
                <>
                  <strong className="font-bold">
                    {t('rewardCentre.holders', { count: item.holders, n: item.holders })}
                  </strong>
                  {part && wearing > 0 && t('rewardCentre.wearing', { n: wearing })}
                </>
              ) : (
                t('rewardCentre.anyone')
              )}
            </p>
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button className="rounded-full" onClick={() => setGiving(true)}>
            <UserPlusIcon aria-hidden="true" />
            {t('rewardCentre.giveOne')}
          </Button>
          <Link
            to={rewardPages.grant([item.key])}
            className={cn(buttonVariants({ variant: 'secondary' }), 'rounded-full')}
          >
            <GiftIcon aria-hidden="true" />
            {t('rewardCentre.grantThis')}
          </Link>
          <Button variant="outline" className="rounded-full" aria-pressed={marked} onClick={onMark}>
            {marked ? (
              <CheckIcon aria-hidden="true" weight="bold" />
            ) : (
              <PlusIcon aria-hidden="true" />
            )}
            {t(marked ? 'rewardCentre.markedThis' : 'rewardCentre.markThis')}
          </Button>
        </div>
        {part && (
          <div className="flex items-center gap-x-5 border-t pt-4">
            <div className="min-w-0 flex-1">
              <h3 id="reward-lock" className="font-semibold">
                {t('rewardCentre.lock')}
              </h3>
              <p className="mt-0.5 max-w-prose text-sm text-muted-foreground">
                {item.locked ? t('rewardCentre.lockOn') : t('rewardCentre.lockOff')}
              </p>
            </div>
            <button
              type="button"
              role="switch"
              aria-checked={item.locked}
              aria-labelledby="reward-lock"
              disabled={busy}
              onClick={() => lock(!item.locked)}
              className="group relative h-11 w-16 shrink-0 rounded-full outline-none focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-60"
            >
              <span className="absolute inset-x-1 top-1.5 h-8 rounded-full bg-input group-aria-checked:bg-primary" />
              <span className="absolute top-2.5 left-2 size-6 rounded-full bg-card transition-[left] group-aria-checked:left-8 motion-reduce:transition-none" />
            </button>
          </div>
        )}
      </div>

      <div className={cn(card, 'flex flex-col gap-3')}>
        <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
          <h3 className="flex-1 basis-48 text-lg font-semibold">{t('rewardCentre.auto')}</h3>
          <span className="text-sm text-muted-foreground">{t('rewardCentre.autoHint')}</span>
        </div>
        {own.length === 0 ? (
          <p
            className={cn(
              'text-sm',
              item.locked && item.holders === 0
                ? 'font-medium text-destructive'
                : 'text-muted-foreground',
            )}
          >
            {t(item.locked ? 'rewardCentre.noRules' : 'rewardCentre.noRulesAnyone')}
          </p>
        ) : (
          <ul className="divide-y" data-testid="reward-rules">
            {own.map((rule) => (
              <li key={rule.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-2.5">
                <span className="min-w-0 flex-1 basis-64">{ruleText(rule, t, language)}</span>
                <Link
                  to={rewardPages.rule(item.key, rule.id)}
                  className={buttonVariants({ size: 'sm', variant: 'outline' })}
                >
                  {t('rules.edit')}
                </Link>
                <Button
                  size="sm"
                  variant="destructive"
                  disabled={busy}
                  onClick={() => void remove(rule)}
                >
                  {t('rules.delete')}
                </Button>
              </li>
            ))}
          </ul>
        )}
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm text-muted-foreground">{t('rewardCentre.startWith')}</span>
          {(['site_login', 'game_login', 'chart_clear', 'dan_clear'] as const).map((kind) => (
            <Link key={kind} to={`${rewardPages.rule(item.key)}&kind=${kind}`} className={starter}>
              {t(`rewardCentre.starters.${kind}`)}
            </Link>
          ))}
          <Link
            to={rewardPages.rule(item.key)}
            className={cn(starter, 'border-transparent text-link')}
          >
            {t('rewardCentre.otherRule')}
          </Link>
        </div>
      </div>

      {item.locked && <Holders item={item} />}
      {giving && <GiveOne item={item} onDismiss={() => setGiving(false)} />}
    </section>
  )
}

/**
 * One item given to one player, found by name, without leaving the item: the commonest thing a
 * manager is asked for. It is a grant like any other, to see and take back in the history.
 */
function GiveOne({ item, onDismiss }: { item: Reward; onDismiss: () => void }) {
  const { t } = useTranslation()
  const session = useSession()
  const { busy, run } = useRun()
  const [notify, setNotify] = useState(true)
  const [given, setGiven] = useState<string[]>([])
  const [error, setError] = useState('')
  // What the last click did, said in the dialog itself: the next player is one click away.
  const [said, setSaid] = useState('')
  const give = async (user: PublicUser) => {
    const name = user.nickname || t('profile.unknownPlayer')
    let got = 0
    setSaid('')
    const failure = await run(
      async () => {
        const made = await api<{ given: number[] }>(
          endpoints.adminRewardGrants,
          jsonRequest(
            'POST',
            {
              items: [item.ref],
              audience: { kind: 'players', players: [user.id] },
              notify,
              note: '',
            },
            session.csrfToken,
          ),
        )
        got = made.given[0] ?? 0
      },
      undefined,
      true,
    )
    setError(failure)
    if (failure) return
    setGiven([...given, user.id])
    setSaid(t(got > 0 ? 'rewardCentre.gaveOne' : 'rewardCentre.hadOne', { name, item: item.name }))
  }
  return (
    <Modal
      title={t('rewardCentre.giveOneTitle', { item: item.name })}
      busy={busy}
      onDismiss={onDismiss}
      className="sm:max-w-xl"
    >
      <div className="space-y-3">
        {error && <Notice>{error}</Notice>}
        {said && <Notice kind="info">{said}</Notice>}
        <UserSearch
          disabled={busy}
          pressed={(id) => given.includes(id)}
          note={(user) => (given.includes(user.id) ? t('rewardCentre.givenMark') : null)}
          onChoose={(user) => {
            if (!given.includes(user.id)) void give(user)
          }}
        />
        <label className="flex min-h-11 items-center gap-3">
          <input
            type="checkbox"
            className="size-5 accent-primary"
            checked={notify}
            onChange={(e) => setNotify(e.target.checked)}
          />
          <span className="font-medium">{t('rewardCentre.notify')}</span>
        </label>
        <p className="text-muted-foreground">{t('rewardCentre.giveOneHint')}</p>
      </div>
    </Modal>
  )
}

/** How a holder came to hold an item, in words. */
function useHow() {
  const { t } = useTranslation()
  return (holder: RewardHolder) =>
    holder.how === 'grant'
      ? (holder.note ? `${holder.note}：` : '') +
        t(`rewardCentre.audience.${holder.audience ?? 'players'}`)
      : t(`rewardCentre.how.${holder.how}`)
}

/** Who holds an item, newest first, each with how they came to and a way to take it back. */
function Holders({ item }: { item: Reward }) {
  const { t } = useTranslation()
  const session = useSession()
  const { busy, run } = useRun()
  const { confirm } = useNotification()
  const when = useWhen()
  const how = useHow()
  const [text, setText] = useState('')
  const [typing, setTyping] = useState(false)
  const [page, setPage] = useState(1)
  const read = useQuery(rewardQueries.holders(item.ref, text, page))
  const total = read.data?.total ?? 0
  const pages = Math.max(1, Math.ceil(total / (read.data?.pageSize ?? 20)))
  const take = async (holder: RewardHolder) => {
    const yes = await confirm({
      message: t('rewardCentre.confirmTake', {
        name: holder.nickname || t('profile.unknownPlayer'),
        item: item.name,
      }),
      confirmLabel: t('rewardCentre.take'),
      destructive: true,
    })
    if (!yes) return
    const ref = item.ref
    void run(
      () =>
        ref.kind === 'title'
          ? api(
              endpoints.adminGrants,
              jsonRequest('DELETE', { userId: holder.id, titleId: ref.titleId }, session.csrfToken),
            )
          : api(
              endpoints.adminDonGrants,
              jsonRequest(
                'DELETE',
                { userId: holder.id, part: ref.part, id: ref.id },
                session.csrfToken,
              ),
            ),
      t('admin.revoked'),
    )
  }
  return (
    <div className={cn(card, 'flex flex-col gap-3')}>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <h3 className="flex-1 basis-48 text-lg font-semibold">
          {t('rewardCentre.whoHolds')}{' '}
          <span className="font-normal text-muted-foreground">
            {t('rewardCentre.people', { count: total, n: total })}
          </span>
        </h3>
        <div className="flex w-56 min-w-0">
          <SearchInput
            value={text}
            onSearch={(next) => {
              setText(next)
              setPage(1)
            }}
            onPendingChange={setTyping}
            label={t('rewardCentre.findHolder')}
            placeholder={t('rewardCentre.findHolder')}
          />
        </div>
      </div>
      {read.error && !read.data ? (
        <Notice>{read.error.message}</Notice>
      ) : !read.data ? (
        <Skeleton className="h-32 w-full rounded-2xl" />
      ) : total === 0 ? (
        <p className="py-6 text-center text-muted-foreground">
          {text ? t('rewardCentre.noHolderFound') : t('rewardCentre.noHolders')}
        </p>
      ) : (
        <div className="overflow-x-auto">
          <table
            className={cn(
              'w-full min-w-[32rem] border-collapse',
              (typing || read.isPlaceholderData) && 'opacity-60',
            )}
            data-testid="reward-holders"
          >
            <thead>
              <tr className="text-left text-xs text-muted-foreground">
                <th scope="col" className="py-2 pr-2 font-medium">
                  {t('rewardCentre.player')}
                </th>
                <th scope="col" className="p-2 font-medium">
                  {t('rewardCentre.howGot')}
                </th>
                <th scope="col" className="p-2 font-medium">
                  {t('rewardCentre.since')}
                </th>
                <th scope="col" className="py-2 pl-2 text-right font-medium">
                  {t('rewardCentre.action')}
                </th>
              </tr>
            </thead>
            <tbody>
              {read.data.holders.map((holder) => (
                <tr key={holder.id} className="border-t">
                  <td className="py-2.5 pr-2">
                    <span className="inline-flex items-center gap-2.5">
                      <UserAvatar
                        nickname={holder.nickname || '?'}
                        avatarPath={holder.avatarPath}
                        className="size-8"
                      />
                      <PlayerLink id={holder.id} className="font-medium hover:underline">
                        {holder.nickname || t('profile.unknownPlayer')}
                      </PlayerLink>
                      {holder.wearing && (
                        <span className="rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                          {t('rewardCentre.wearingNow')}
                        </span>
                      )}
                    </span>
                  </td>
                  <td className="p-2">{how(holder)}</td>
                  <td className="p-2 whitespace-nowrap text-muted-foreground">
                    {when(holder.since)}
                  </td>
                  <td className="py-2.5 pl-2 text-right">
                    <Button
                      size="sm"
                      variant="outline"
                      className="text-destructive"
                      disabled={busy}
                      onClick={() => void take(holder)}
                    >
                      {t('rewardCentre.take')}
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {pages > 1 && <Pager page={page} pages={pages} onPage={setPage} />}
    </div>
  )
}

function Pager({
  page,
  pages,
  onPage,
}: {
  page: number
  pages: number
  onPage: (page: number) => void
}) {
  const { t } = useTranslation()
  return (
    <div className="flex items-center justify-end gap-3 text-sm">
      <Button size="sm" variant="outline" disabled={page <= 1} onClick={() => onPage(page - 1)}>
        {t('rewardCentre.previous')}
      </Button>
      <span className="text-muted-foreground tabular-nums">
        {page} / {pages}
      </span>
      <Button size="sm" variant="outline" disabled={page >= pages} onClick={() => onPage(page + 1)}>
        {t('rewardCentre.next')}
      </Button>
    </div>
  )
}

/** An item a grant or a rule names: as the library has it, or by its key when it has gone. */
function Named({
  item,
  find,
  catalog,
}: {
  item: RewardRef
  find: (ref: RewardRef) => Reward | undefined
  catalog: Catalog | null
}) {
  const reward = find(item)
  return reward ? (
    <Link to={rewardPages.library(reward.key)} className="inline-flex min-w-0 hover:underline">
      <RewardName reward={reward} catalog={catalog} />
    </Link>
  ) : (
    <code className="text-xs">{rewardKey(item)}</code>
  )
}

/** What was given: the managers' grants, each to look at and take back, and what the rules gave. */
function History() {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const session = useSession()
  const { busy, run } = useRun()
  const { confirm } = useNotification()
  const when = useWhen()
  const library = useRewardLibrary()
  const [by, setBy] = useState<'managers' | 'rules'>('managers')
  const [page, setPage] = useState(1)
  const [looking, setLooking] = useState<RewardGrant | null>(null)
  const [text, setText] = useState('')
  const [typing, setTyping] = useState(false)
  const read = useQuery(rewardQueries.grants(page))
  if (!read.data)
    return read.error ? (
      <Notice>{read.error.message}</Notice>
    ) : (
      <Skeleton className="h-64 w-full rounded-3xl" />
    )
  const pages = Math.max(1, Math.ceil(read.data.total / read.data.pageSize))
  const whom = (grant: RewardGrant) => {
    if (grant.audience === 'holders' && grant.audienceDetail.item) {
      const of = library.find(grant.audienceDetail.item)
      return t('rewardCentre.audienceHolders', {
        item: of?.name ?? rewardKey(grant.audienceDetail.item),
      })
    }
    return t(`rewardCentre.audience.${grant.audience}`)
  }
  // Who gave: by nickname; a manager the site keeps no name of is not shown by their ID, but
  // what a migration gave says which.
  const giver = (grant: RewardGrant) =>
    grant.createdBy.nickname ||
    (/^[0-9a-f]{32}$/.test(grant.createdBy.id)
      ? t('profile.unknownPlayer')
      : grant.createdBy.id || t('rewardCentre.unknown'))
  const takeBack = async (grant: RewardGrant) => {
    const yes = await confirm({
      message: t('rewardCentre.confirmRevoke', {
        n: grant.given.reduce((sum, n) => sum + n, 0),
      }),
      confirmLabel: t('rewardCentre.revoke'),
      destructive: true,
    })
    if (yes)
      void run(
        () =>
          api<{ taken: number }>(
            endpoints.adminRewardGrant(grant.id),
            jsonRequest('DELETE', {}, session.csrfToken),
          ),
        (result) => t('rewardCentre.revoked', { n: result.taken }),
      )
  }
  const rule = (given: RuleGiven) =>
    library.rules.find((candidate) => candidate.id === given.ruleId)
  const named = (item: RewardRef) => library.find(item)?.name ?? rewardKey(item)
  // The grants of this page that say the words: in an item's name, the note, or who gave.
  const words = text.trim().toLowerCase()
  const grants = read.data.grants.filter(
    (grant) =>
      !words ||
      [grant.note, giver(grant), ...grant.items.map(named)].some((said) =>
        said.toLowerCase().includes(words),
      ),
  )
  const given = read.data.rules.filter(
    (one) => !words || named(one.item).toLowerCase().includes(words),
  )
  return (
    <div className="space-y-4">
      <div
        role="group"
        aria-label={t('rewardCentre.bySource')}
        className="flex flex-wrap items-center gap-2"
      >
        <button
          type="button"
          className={chip}
          aria-pressed={by === 'managers'}
          onClick={() => setBy('managers')}
        >
          {t('rewardCentre.byManagers')}
          <span className="opacity-70">{read.data.total}</span>
        </button>
        <button
          type="button"
          className={chip}
          aria-pressed={by === 'rules'}
          onClick={() => setBy('rules')}
        >
          {t('rewardCentre.byRules')}
          <span className="opacity-70">{read.data.rules.length}</span>
        </button>
        <div className="ml-auto flex w-full min-w-0 sm:w-96">
          <SearchInput
            value={text}
            onSearch={setText}
            onPendingChange={setTyping}
            label={t('rewardCentre.findGrant')}
            placeholder={t('rewardCentre.findGrant')}
          />
        </div>
      </div>
      <section
        aria-label={t('rewardCentre.tabs.history')}
        className={cn(card, (typing || read.isPlaceholderData) && 'opacity-60')}
      >
        {by === 'managers' ? (
          grants.length === 0 ? (
            <p className="py-10 text-center text-muted-foreground">
              {t(words ? 'rewardCentre.noGrantFound' : 'rewardCentre.noGrants')}
            </p>
          ) : (
            <ul className="divide-y" data-testid="reward-grants">
              {grants.map((grant) => (
                <li
                  key={grant.id}
                  className={cn(
                    'flex flex-wrap items-center gap-x-6 gap-y-3 py-4',
                    grant.revokedAt && 'opacity-60',
                  )}
                >
                  <div className="flex min-w-0 flex-1 basis-72 flex-col gap-2">
                    {grant.items.map((item, n) => (
                      <div key={rewardKey(item)} className="flex flex-wrap items-center gap-x-3">
                        <Named item={item} find={library.find} catalog={library.catalog} />
                        <span className="text-sm text-muted-foreground">
                          {t('rewardCentre.givenTo', { n: grant.given[n] ?? 0 })}
                        </span>
                      </div>
                    ))}
                  </div>
                  <div className="min-w-0 flex-1 basis-56 text-sm">
                    <p className="font-medium">
                      {whom(grant)}
                      {t('rewardCentre.ofPlayers', { n: grant.players })}
                    </p>
                    <p className="text-muted-foreground">
                      {giver(grant)}
                      {grant.note && `：${grant.note}`}
                    </p>
                    <p className="text-muted-foreground">
                      {when(grant.createdAt)}
                      {!grant.notify && t('rewardCentre.quiet')}
                      {grant.revokedAt &&
                        t('rewardCentre.revokedAt', { when: when(grant.revokedAt) })}
                    </p>
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <Button size="sm" variant="outline" onClick={() => setLooking(grant)}>
                      {t('rewardCentre.seePlayers')}
                    </Button>
                    <Link
                      to={rewardPages.grant(grant.items.map(rewardKey))}
                      state={{ again: grant } satisfies GrantAgain}
                      className={buttonVariants({ size: 'sm', variant: 'outline' })}
                    >
                      <ArrowCounterClockwiseIcon aria-hidden="true" />
                      {t('rewardCentre.again')}
                    </Link>
                    {!grant.revokedAt && (
                      <Button
                        size="sm"
                        variant="outline"
                        className="text-destructive"
                        disabled={busy}
                        onClick={() => void takeBack(grant)}
                      >
                        {t('rewardCentre.revoke')}
                      </Button>
                    )}
                  </div>
                </li>
              ))}
            </ul>
          )
        ) : given.length === 0 ? (
          <p className="py-10 text-center text-muted-foreground">
            {t(words ? 'rewardCentre.noGrantFound' : 'rewardCentre.noRuleGiven')}
          </p>
        ) : (
          <ul className="divide-y" data-testid="reward-rule-given">
            {given.map((given) => {
              const still = rule(given)
              return (
                <li key={given.ruleId} className="flex flex-wrap items-center gap-x-6 gap-y-3 py-4">
                  <div className="flex min-w-0 flex-1 basis-72 flex-wrap items-center gap-x-3">
                    <Named item={given.item} find={library.find} catalog={library.catalog} />
                    <span className="text-sm text-muted-foreground">
                      {t('rewardCentre.givenTo', { n: given.count })}
                    </span>
                  </div>
                  <div className="min-w-0 flex-1 basis-56 text-sm">
                    <p className="font-medium">
                      {still
                        ? ruleText(still, t, language)
                        : given.kind
                          ? t(`rules.kinds.${given.kind}`)
                          : ''}
                      {given.gone && t('rewardCentre.ruleGone')}
                    </p>
                    <p className="text-muted-foreground">
                      {t('rewardCentre.fromTo', {
                        from: when(given.first),
                        to: when(given.last),
                      })}
                    </p>
                  </div>
                </li>
              )
            })}
          </ul>
        )}
        {by === 'managers' && pages > 1 && <Pager page={page} pages={pages} onPage={setPage} />}
      </section>
      <p className="max-w-prose rounded-2xl bg-accent px-4 py-3 text-sm text-muted-foreground">
        {t('rewardCentre.revokeHint')}
      </p>
      {looking && (
        <Receivers
          grant={looking}
          name={(n) => {
            const ref = looking.items[n]
            return ref ? named(ref) : ''
          }}
          onDismiss={() => setLooking(null)}
        />
      )}
    </div>
  )
}

/** Whom a grant gave what; what a player no longer has by it is struck through. */
function Receivers({
  grant,
  name,
  onDismiss,
}: {
  grant: RewardGrant
  name: (place: number) => string
  onDismiss: () => void
}) {
  const { t } = useTranslation()
  const read = useQuery(rewardQueries.receivers(grant.id))
  return (
    <Modal
      title={t('rewardCentre.receivers', { n: read.data?.length ?? grant.players })}
      onDismiss={onDismiss}
      className="sm:max-w-xl"
    >
      {read.error ? (
        <Notice>{read.error.message}</Notice>
      ) : !read.data ? (
        <Skeleton className="h-40 w-full rounded-2xl" />
      ) : read.data.length === 0 ? (
        <p className="py-6 text-center text-muted-foreground">{t('rewardCentre.noReceivers')}</p>
      ) : (
        <ul className="max-h-[60vh] divide-y overflow-y-auto">
          {read.data.map((player) => (
            <li key={player.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2.5">
              <UserAvatar
                nickname={player.nickname || '?'}
                avatarPath={player.avatarPath}
                className="size-8"
              />
              <PlayerLink id={player.id} className="font-medium hover:underline">
                {player.nickname || t('profile.unknownPlayer')}
              </PlayerLink>
              <span className="ml-auto flex flex-wrap gap-x-3 text-sm text-muted-foreground">
                {player.items.map((place) => (
                  <span
                    key={place}
                    className={player.kept.includes(place) ? undefined : 'line-through'}
                  >
                    {name(place)}
                  </span>
                ))}
              </span>
            </li>
          ))}
        </ul>
      )}
    </Modal>
  )
}
