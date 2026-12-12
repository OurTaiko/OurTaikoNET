// The reward centre's library: every item as a tile, to open one or to mark several, and the
// tray that acts on what is marked.
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import {
  CheckIcon,
  GiftIcon,
  LightningIcon,
  LockIcon,
  LockOpenIcon,
  PlusIcon,
  XIcon,
} from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type { Catalog } from '@players/don-catalog'
import { KindChips, listed, RewardPicture } from '@players/components/reward-parts'
import { invalidatePlayers } from '@players/queries'
import {
  filterRewards,
  inState,
  maxGrantItems,
  rewardPages,
  rewardRange,
  rewardStates,
  rewardWhat,
  type Reward,
  type RewardKind,
  type RewardState,
} from '@players/rewards'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
import { SearchInput } from '@sitekit/components/search-input'
import { Button, buttonVariants } from '@sitekit/components/ui/button'
import { cn } from '@sitekit/lib/utils'
import { useNotification } from '@sitekit/notification-context'

const chip =
  'inline-flex min-h-9 items-center gap-1.5 rounded-full border px-3.5 text-sm outline-none focus-visible:ring-3 focus-visible:ring-ring/50 aria-pressed:border-transparent aria-pressed:bg-secondary aria-pressed:font-semibold aria-pressed:text-secondary-foreground'

/** True when a key press is typing into a field, which the page's shortcuts leave alone. */
const typingInto = (target: EventTarget | null) =>
  target instanceof HTMLElement &&
  (target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName))

/**
 * The library, narrowed by words, kind and standing. A tile opens its item; its corner mark (or
 * a click with Shift or ⌘/Ctrl held) marks it for the tray, Shift marking everything since the
 * last one. `/` goes to the search box.
 */
export function RewardLibrary({
  all,
  catalog,
  open,
  marked,
  narrow,
  onOpen,
  onMark,
  onAdd,
}: {
  all: Reward[]
  catalog: Catalog | null
  /** The key of the item open beside the library, '' for none. */
  open: string
  marked: string[]
  /** The library stands beside an open item: it keeps to a column. */
  narrow: boolean
  onOpen: (key: string) => void
  onMark: (keys: string[]) => void
  onAdd: () => void
}) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const [typing, setTyping] = useState(false)
  const [kind, setKind] = useState<RewardKind | 'all'>('all')
  const [state, setState] = useState<RewardState>('held')
  const [more, setMore] = useState(1)
  const [last, setLast] = useState('')
  const box = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const key = (event: KeyboardEvent) => {
      if (event.key !== '/' || event.metaKey || event.ctrlKey || event.altKey) return
      if (typingInto(event.target)) return
      const input = box.current?.querySelector('input')
      if (!input) return
      event.preventDefault()
      input.focus()
      input.select()
    }
    window.addEventListener('keydown', key)
    return () => window.removeEventListener('keydown', key)
  }, [])

  const ofKind = filterRewards(all, { kind, state: 'all', text })
  const shown = ofKind.filter((item) => inState(item, state))
  const on = new Set(marked)
  const mark = (item: Reward, range: boolean) => {
    if (range && last) {
      onMark([...new Set([...marked, ...rewardRange(shown, last, item.key).map((i) => i.key)])])
    } else {
      onMark(on.has(item.key) ? marked.filter((key) => key !== item.key) : [...marked, item.key])
    }
    setLast(item.key)
  }
  const allOn = shown.length > 0 && shown.every((item) => on.has(item.key))
  return (
    <section
      aria-label={t('rewardCentre.tabs.library')}
      className={cn(
        'flex min-w-0 flex-col gap-4 rounded-3xl bg-card p-4 sm:p-5',
        narrow ? 'hidden lg:flex lg:w-[24.5rem] lg:shrink-0' : 'w-full',
      )}
    >
      <div ref={box} className="flex flex-wrap items-center gap-2">
        <div className="flex min-w-0 flex-1 basis-64">
          <SearchInput
            value={text}
            onSearch={setText}
            onPendingChange={setTyping}
            label={t('rewardCentre.search')}
            placeholder={t('rewardCentre.searchPlaceholder')}
          />
        </div>
        <Button variant="ghost" onClick={onAdd}>
          <PlusIcon aria-hidden="true" />
          {t('donItems.addHeading')}
        </Button>
      </div>
      <KindChips all={all} value={kind} onChange={setKind} />
      <div
        role="group"
        aria-label={t('rewardCentre.byState')}
        className="flex flex-wrap gap-2 border-t pt-4"
      >
        {rewardStates.map((name) => {
          const count = ofKind.filter((item) => inState(item, name)).length
          return (
            <button
              key={name}
              type="button"
              className={cn(chip, name === 'stuck' && count > 0 && 'border-destructive/50')}
              aria-pressed={state === name}
              onClick={() => {
                setState(name)
                setMore(1)
              }}
            >
              {t(`rewardCentre.states.${name}`)}
              <span className="tabular-nums opacity-70">{count}</span>
            </button>
          )
        })}
      </div>
      <p className="-mb-1 flex flex-wrap items-center gap-x-3 text-sm text-muted-foreground">
        <span className="min-w-0 flex-1 basis-48">{t(`rewardCentre.stateHint.${state}`)}</span>
        {shown.length > 0 && (
          <button
            type="button"
            className="min-h-9 rounded-full px-2 font-medium text-link outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
            onClick={() =>
              onMark(
                allOn
                  ? marked.filter((key) => !shown.some((item) => item.key === key))
                  : [...new Set([...marked, ...shown.map((item) => item.key)])],
              )
            }
          >
            {allOn
              ? t('rewardCentre.markNone', { n: shown.length })
              : t('rewardCentre.markAll', { n: shown.length })}
          </button>
        )}
      </p>
      {shown.length === 0 ? (
        <p className="py-10 text-center text-sm text-muted-foreground">
          {t(state === 'stuck' && !text ? 'rewardCentre.noStuck' : 'rewardCentre.noMatch')}
        </p>
      ) : (
        <ul
          className={cn(
            'grid grid-cols-[repeat(auto-fill,minmax(6.75rem,1fr))] gap-2',
            typing && 'opacity-60',
          )}
          data-testid="rewards"
        >
          {shown.slice(0, listed * more).map((item) => (
            <Tile
              key={item.key}
              item={item}
              catalog={catalog}
              open={item.key === open}
              marked={on.has(item.key)}
              onOpen={() => onOpen(item.key)}
              onMark={(range) => mark(item, range)}
            />
          ))}
        </ul>
      )}
      {shown.length > listed * more && (
        <Button variant="outline" onClick={() => setMore(more + 1)}>
          {t('rewardCentre.showMore', { n: shown.length - listed * more })}
        </Button>
      )}
    </section>
  )
}

function Tile({
  item,
  catalog,
  open,
  marked,
  onOpen,
  onMark,
}: {
  item: Reward
  catalog: Catalog | null
  open: boolean
  marked: boolean
  onOpen: () => void
  onMark: (range: boolean) => void
}) {
  const { t } = useTranslation()
  const stuck = inState(item, 'stuck')
  return (
    <li className="group relative">
      <button
        type="button"
        aria-current={open}
        title={`${item.name}（${rewardWhat(t, item.ref)}）`}
        onClick={(event) => {
          if (event.shiftKey || event.metaKey || event.ctrlKey) onMark(event.shiftKey)
          else onOpen()
        }}
        className={cn(
          'flex w-full flex-col gap-1.5 rounded-2xl border-2 border-transparent p-1.5 text-left outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=true]:border-primary aria-[current=true]:bg-secondary/50',
          marked && 'bg-secondary/70 hover:bg-secondary',
        )}
      >
        <RewardPicture
          reward={item}
          catalog={catalog}
          large
          className="aspect-square size-auto w-full rounded-xl"
        />
        <span className="flex w-full min-w-0 flex-col px-1 pb-0.5">
          <span className="truncate text-sm font-semibold">{item.name}</span>
          <span
            className={cn(
              'flex items-center gap-1 truncate text-xs text-muted-foreground',
              stuck && 'font-medium text-destructive',
            )}
          >
            {item.rules > 0 && (
              <LightningIcon
                aria-label={t('rewardCentre.ruled')}
                weight="fill"
                className="size-3 shrink-0 text-primary"
              />
            )}
            {item.kind !== 'title' && item.locked && (
              <LockIcon
                aria-label={t('rewardCentre.locked')}
                weight="fill"
                className="size-3 shrink-0"
              />
            )}
            <span className="truncate">
              {!item.locked
                ? t('rewardCentre.anyoneShort')
                : stuck
                  ? t('rewardCentre.nobody')
                  : t('rewardCentre.people', { count: item.holders, n: item.holders })}
            </span>
          </span>
        </span>
      </button>
      <button
        type="button"
        role="checkbox"
        aria-checked={marked}
        aria-label={t('rewardCentre.mark', { name: item.name })}
        onClick={(event) => onMark(event.shiftKey)}
        className={cn(
          'absolute top-0 left-0 flex size-11 items-start justify-start p-2.5 outline-none',
          // Shown where there is no pointer to hover with, and once anything is marked.
          'opacity-0 group-hover:opacity-100 focus-visible:opacity-100 aria-checked:opacity-100 pointer-coarse:opacity-100',
        )}
      >
        <span
          className={cn(
            'flex size-6 items-center justify-center rounded-full border-2 border-input bg-card',
            marked && 'border-primary bg-primary text-primary-foreground',
          )}
        >
          {marked && <CheckIcon aria-hidden="true" weight="bold" className="size-3.5" />}
        </span>
      </button>
    </li>
  )
}

/**
 * What is marked, and what can be done with all of it at once: given in one grant, or, the
 * parts among it, locked or unlocked. It stays at the foot of the window while anything is marked.
 */
export function RewardTray({
  items,
  catalog,
  onClear,
}: {
  items: Reward[]
  catalog: Catalog | null
  onClear: () => void
}) {
  const { t } = useTranslation()
  const session = useSession()
  const { busy, run } = useRun()
  const { confirm } = useNotification()
  if (items.length === 0) return null
  const parts = items.flatMap((item) =>
    item.ref.kind === 'don_item' ? [{ ref: item.ref, locked: item.locked }] : [],
  )
  const toLock = parts.filter((part) => !part.locked)
  const toUnlock = parts.filter((part) => part.locked)
  const lock = async (locked: boolean) => {
    const these = locked ? toLock : toUnlock
    const yes = await confirm({
      message: t(locked ? 'rewardCentre.confirmLockMany' : 'rewardCentre.confirmUnlockMany', {
        n: these.length,
      }),
      confirmLabel: t(locked ? 'rewardCentre.lockMany' : 'rewardCentre.unlockMany', {
        n: these.length,
      }),
    })
    if (!yes) return
    void run(
      async () => {
        let given = 0
        try {
          for (const { ref } of these) {
            const answer = await api<{ given: number }>(
              endpoints.adminDonLock(ref.part, ref.id),
              jsonRequest('PUT', { locked }, session.csrfToken),
            )
            given += answer.given
          }
        } catch (e) {
          // Those before the one that failed are done: the page shows them as they are now.
          await invalidatePlayers()
          throw e
        }
        return given
      },
      (given) =>
        locked
          ? t('rewardCentre.lockedMany', { n: these.length, given })
          : t('rewardCentre.unlockedMany', { n: these.length }),
    )
  }
  const tooMany = items.length > maxGrantItems
  const quiet =
    'rounded-full border-background/30 bg-transparent text-background hover:bg-background/15 hover:text-background'
  // It stands over the site's bottom bar where there is one (below lg).
  return (
    <div className="pointer-events-none sticky bottom-22 z-20 flex justify-center lg:bottom-4">
      <section
        aria-label={t('rewardCentre.tray')}
        className="pointer-events-auto flex max-w-full flex-wrap items-center gap-x-3 gap-y-2 rounded-[2rem] bg-foreground py-2 pr-2 pl-3 text-background shadow-elev-3"
        data-testid="reward-tray"
      >
        <span className="flex items-center">
          {items.slice(0, 4).map((item) => (
            <RewardPicture
              key={item.key}
              reward={item}
              catalog={catalog}
              className="-ml-2 size-9 rounded-full border-2 border-foreground first:ml-0"
            />
          ))}
        </span>
        <span className="font-semibold tabular-nums" aria-live="polite">
          {t('rewardCentre.markedCount', { count: items.length, n: items.length })}
        </span>
        {tooMany && (
          <span className="text-sm opacity-80">
            {t('rewardCentre.tooManyItems', { n: maxGrantItems })}
          </span>
        )}
        <span className="flex flex-wrap items-center gap-2">
          {toLock.length > 0 && (
            <Button
              variant="outline"
              className={quiet}
              disabled={busy}
              onClick={() => void lock(true)}
            >
              <LockIcon aria-hidden="true" />
              {t('rewardCentre.lockMany', { n: toLock.length })}
            </Button>
          )}
          {toUnlock.length > 0 && (
            <Button
              variant="outline"
              className={quiet}
              disabled={busy}
              onClick={() => void lock(false)}
            >
              <LockOpenIcon aria-hidden="true" />
              {t('rewardCentre.unlockMany', { n: toUnlock.length })}
            </Button>
          )}
          {tooMany ? (
            <Button className="rounded-full" disabled>
              <GiftIcon aria-hidden="true" />
              {t('rewardCentre.grantMarked', { n: items.length })}
            </Button>
          ) : (
            <Link
              to={rewardPages.grant(items.map((item) => item.key))}
              className={cn(buttonVariants(), 'rounded-full')}
            >
              <GiftIcon aria-hidden="true" />
              {t('rewardCentre.grantMarked', { n: items.length })}
            </Link>
          )}
          <Button
            variant="ghost"
            size="icon"
            aria-label={t('rewardCentre.markClear')}
            className="rounded-full text-background hover:bg-background/15 hover:text-background"
            onClick={onClear}
          >
            <XIcon aria-hidden="true" weight="bold" />
          </Button>
        </span>
      </section>
    </div>
  )
}
