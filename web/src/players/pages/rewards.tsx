import { useState } from 'react'
import { Link, Navigate, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { GiftIcon, LightningIcon, PlusIcon } from '@phosphor-icons/react'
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
import {
  KindChips,
  listed,
  LockMark,
  RewardName,
  RewardPicture,
  useRewardLibrary,
} from '@players/components/reward-parts'
import { Notice } from '@players/notice'
import { refreshDonCatalog } from '@players/queries'
import { ruleText } from '@players/reward-rules'
import {
  filterRewards,
  rewardKey,
  rewardPages,
  rewardQueries,
  rewardWhat,
  rulesOf,
  type Reward,
  type RewardKind,
} from '@players/rewards'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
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
 * parts of the 3D Don) in one library, and for the item chosen its lock, the rules that give it by
 * themselves and who holds it; and, on its other tab, what was given.
 */
export function RewardCentrePage() {
  const { t } = useTranslation()
  const session = useSession()
  const [params, setParams] = useSearchParams()
  if (session.loading) return null
  if (!session.user?.isAdmin) return <Navigate to="/" replace />
  const history = params.get('tab') === 'history'
  const chosen = params.get('item') ?? ''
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
    <div className="space-y-6">
      <header className="flex flex-wrap items-end gap-x-6 gap-y-4">
        <div className="min-w-0 flex-1 basis-80 space-y-1.5">
          <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">
            {t('shell.rewardCentre')}
          </h1>
          <p className="max-w-prose text-muted-foreground">
            {history ? t('rewardCentre.historyIntro') : t('rewardCentre.intro')}
          </p>
        </div>
        <div
          role="tablist"
          aria-label={t('shell.rewardCentre')}
          className="flex gap-1 rounded-full bg-accent p-1"
        >
          {tab('library', t('rewardCentre.tabs.library'))}
          {tab('history', t('rewardCentre.tabs.history'))}
        </div>
        <Link
          to={rewardPages.grant(chosen ? [chosen] : [])}
          className={cn(buttonVariants({ size: 'lg' }), 'rounded-full')}
        >
          <GiftIcon aria-hidden="true" />
          {t('rewardCentre.grant')}
        </Link>
      </header>
      {history ? <History /> : <Library chosen={chosen} />}
    </div>
  )
}

function Library({ chosen }: { chosen: string }) {
  const { t } = useTranslation()
  const [, setParams] = useSearchParams()
  const library = useRewardLibrary()
  const [text, setText] = useState('')
  const [typing, setTyping] = useState(false)
  const [kind, setKind] = useState<RewardKind | 'all'>('all')
  const [locked, setLocked] = useState(true)
  const [ruled, setRuled] = useState(false)
  const [more, setMore] = useState(1)
  const [adding, setAdding] = useState(false)
  const all = library.all
  if (!all)
    return library.error ? (
      <Notice>{library.error}</Notice>
    ) : (
      <Skeleton className="h-96 w-full rounded-3xl" />
    )
  const shown = filterRewards(all, { kind, locked, ruled, text })
  const item = all.find((reward) => reward.key === chosen)
  const anyones = all.filter((reward) => !reward.locked).length
  return (
    <div className="flex flex-wrap items-start gap-6">
      <section
        aria-label={t('rewardCentre.tabs.library')}
        className={cn(card, 'flex w-full max-w-md min-w-0 flex-1 basis-88 flex-col gap-4')}
      >
        <SearchInput
          value={text}
          onSearch={setText}
          onPendingChange={setTyping}
          label={t('rewardCentre.search')}
          placeholder={t('rewardCentre.searchPlaceholder')}
        />
        <KindChips all={all} value={kind} onChange={setKind} />
        <div
          role="group"
          aria-label={t('rewardCentre.byState')}
          className="flex flex-wrap gap-2 border-t pt-4"
        >
          <button
            type="button"
            className={chip}
            aria-pressed={locked}
            onClick={() => setLocked(!locked)}
          >
            {t('rewardCentre.onlyHeld')}
            <span className="opacity-70">{all.filter((reward) => reward.locked).length}</span>
          </button>
          <button
            type="button"
            className={chip}
            aria-pressed={ruled}
            onClick={() => setRuled(!ruled)}
          >
            {t('rewardCentre.onlyRuled')}
            <span className="opacity-70">{all.filter((reward) => reward.rules > 0).length}</span>
          </button>
        </div>
        {shown.length === 0 ? (
          <p className="py-8 text-center text-sm text-muted-foreground">
            {t('rewardCentre.noMatch')}
          </p>
        ) : (
          <ul className={cn('flex flex-col gap-1', typing && 'opacity-60')} data-testid="rewards">
            {shown.slice(0, listed * more).map((reward) => (
              <li key={reward.key}>
                <button
                  type="button"
                  aria-current={reward.key === chosen}
                  onClick={() => setParams({ item: reward.key }, { replace: true })}
                  className="flex w-full items-center gap-3.5 rounded-2xl border-2 border-transparent px-3 py-2.5 text-left outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=true]:border-primary aria-[current=true]:bg-secondary/50"
                >
                  <RewardPicture reward={reward} catalog={library.catalog} />
                  <span className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate font-semibold">{reward.name}</span>
                    <span
                      className={cn(
                        'truncate text-xs text-muted-foreground',
                        reward.locked && reward.holders === 0 && 'font-medium text-destructive',
                      )}
                    >
                      {rewardWhat(t, reward.ref)}
                      {reward.locked &&
                        t('rewardCentre.heldBy', { count: reward.holders, n: reward.holders })}
                    </span>
                  </span>
                  {reward.rules > 0 && (
                    <LightningIcon
                      aria-label={t('rewardCentre.ruled')}
                      weight="fill"
                      className="size-4 shrink-0 text-primary"
                    />
                  )}
                  {reward.kind !== 'title' && reward.locked && <LockMark />}
                </button>
              </li>
            ))}
          </ul>
        )}
        {shown.length > listed * more && (
          <Button variant="outline" onClick={() => setMore(more + 1)}>
            {t('rewardCentre.showMore', { n: shown.length - listed * more })}
          </Button>
        )}
        {locked && anyones > 0 && (
          <p className="rounded-2xl bg-muted px-4 py-3 text-sm text-muted-foreground">
            {t('rewardCentre.anyones', { n: anyones })}
          </p>
        )}
        <Button variant="ghost" className="self-start" onClick={() => setAdding(true)}>
          <PlusIcon aria-hidden="true" />
          {t('donItems.addHeading')}
        </Button>
      </section>
      <div className="min-w-0 flex-[999] basis-[34rem]">
        {item ? (
          <Chosen key={item.key} item={item} rules={library.rules} catalog={library.catalog} />
        ) : (
          <p className={cn(card, 'py-16 text-center text-muted-foreground')}>
            {t('rewardCentre.choose')}
          </p>
        )}
      </div>
      {adding && <AddPart onDismiss={() => setAdding(false)} />}
    </div>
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

/** The item chosen: what it is, its lock, what gives it by itself, and who holds it. */
function Chosen({
  item,
  rules,
  catalog,
}: {
  item: Reward
  rules: RewardRule[]
  catalog: Catalog | null
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const session = useSession()
  const { busy, run } = useRun()
  const { confirm } = useNotification()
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
  return (
    <section aria-label={item.name} className="flex flex-col gap-4">
      <div className={cn(card, 'flex flex-wrap items-center gap-6')}>
        <RewardPicture reward={item} catalog={catalog} className="size-32 rounded-3xl" />
        <div className="min-w-0 flex-1 basis-64 space-y-1.5">
          <h2 className="text-2xl font-bold sm:text-3xl">{item.name}</h2>
          <p className="text-muted-foreground">{rewardWhat(t, item.ref)}</p>
          <p className="pt-1">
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
        <div className="flex flex-1 basis-48 flex-col gap-2.5 sm:max-w-56">
          <Link
            to={rewardPages.grant([item.key])}
            className={cn(buttonVariants({ size: 'lg' }), 'rounded-full')}
          >
            {t('rewardCentre.grantThis')}
          </Link>
          <Link
            to={rewardPages.rule(item.key)}
            className={cn(buttonVariants({ size: 'lg', variant: 'secondary' }), 'rounded-full')}
          >
            {t('rewardCentre.ruleThis')}
          </Link>
        </div>
      </div>

      {part && (
        <div className={cn(card, 'flex flex-wrap items-center gap-x-6 gap-y-4')}>
          <div className="min-w-0 flex-1 basis-72">
            <h3 id="reward-lock" className="text-lg font-semibold">
              {t('rewardCentre.lock')}
            </h3>
            <p className="mt-1 max-w-prose text-muted-foreground">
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

      <div className={cn(card, 'flex flex-col gap-4')}>
        <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
          <h3 className="flex-1 basis-48 text-lg font-semibold">{t('rewardCentre.auto')}</h3>
          <span className="text-sm text-muted-foreground">{t('rewardCentre.autoHint')}</span>
        </div>
        {own.length === 0 ? (
          <div className="flex flex-col gap-3 rounded-2xl border-2 border-dashed border-primary/40 bg-secondary/40 p-5">
            <p className="font-semibold text-secondary-foreground">
              {t(item.locked ? 'rewardCentre.noRules' : 'rewardCentre.noRulesAnyone')}
            </p>
            <p className="text-sm">{t('rewardCentre.startWith')}</p>
            <div className="flex flex-wrap gap-2">
              {(['site_login', 'game_login', 'chart_clear', 'dan_clear'] as const).map((kind) => (
                <Link
                  key={kind}
                  to={`${rewardPages.rule(item.key)}&kind=${kind}`}
                  className="inline-flex min-h-11 items-center rounded-full border border-primary/40 bg-card px-4 font-medium text-secondary-foreground outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
                >
                  {t(`rewardCentre.starters.${kind}`)}
                </Link>
              ))}
            </div>
          </div>
        ) : (
          <ul className="divide-y" data-testid="reward-rules">
            {own.map((rule) => (
              <li key={rule.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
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
      </div>

      {item.locked && <Holders item={item} />}
    </section>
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
  return (
    <div className="space-y-4">
      <div role="group" aria-label={t('rewardCentre.bySource')} className="flex flex-wrap gap-2">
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
      </div>
      <section
        aria-label={t('rewardCentre.tabs.history')}
        className={cn(card, read.isPlaceholderData && 'opacity-60')}
      >
        {by === 'managers' ? (
          read.data.grants.length === 0 ? (
            <p className="py-10 text-center text-muted-foreground">{t('rewardCentre.noGrants')}</p>
          ) : (
            <ul className="divide-y" data-testid="reward-grants">
              {read.data.grants.map((grant) => (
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
                  <div className="flex gap-2">
                    <Button size="sm" variant="outline" onClick={() => setLooking(grant)}>
                      {t('rewardCentre.seePlayers')}
                    </Button>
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
        ) : read.data.rules.length === 0 ? (
          <p className="py-10 text-center text-muted-foreground">{t('rewardCentre.noRuleGiven')}</p>
        ) : (
          <ul className="divide-y" data-testid="reward-rule-given">
            {read.data.rules.map((given) => {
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
            return ref ? (library.find(ref)?.name ?? rewardKey(ref)) : ''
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
