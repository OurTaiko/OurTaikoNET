// What the pages of the reward centre share: the library as one reading, an item's picture and
// its line in a list, and the dialog that finds an item.
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { CheckIcon, LockIcon } from '@phosphor-icons/react'
import type { RewardRef } from '@players/api/types'
import type { Catalog } from '@players/don-catalog'
import { TitleBand } from '@players/components/nameplate'
import { donCatalogQuery } from '@players/queries'
import {
  filterRewards,
  kindName,
  rewardKey,
  rewardKinds,
  rewardLibrary,
  rewardQueries,
  rewardWhat,
  type Reward,
  type RewardKind,
} from '@players/rewards'
import { useTitles } from '@players/pages/titles'
import { SearchInput } from '@sitekit/components/search-input'
import { Button } from '@sitekit/components/ui/button'
import { DialogClose } from '@sitekit/components/ui/dialog'
import { donImage, donSource } from '@sitekit/don3d'
import { cn } from '@sitekit/lib/utils'
import { Modal } from '@sitekit/notifications'

/**
 * Everything that can be given, with how each item stands; the rules that give items and the
 * categories a rule may name (the title catalog lists every rule, those that give parts of the
 * Don too). `all` is null until all of it is read.
 */
export function useRewardLibrary() {
  const { i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const { titles, rules, categories, error } = useTitles()
  const catalog = useQuery(donCatalogQuery)
  const standings = useQuery(rewardQueries.standings())
  const all = useMemo(
    () =>
      titles && catalog.data && standings.data
        ? rewardLibrary(titles, catalog.data, standings.data, language)
        : null,
    [titles, catalog.data, standings.data, language],
  )
  const byKey = useMemo(() => new Map((all ?? []).map((item) => [item.key, item])), [all])
  return {
    all,
    /** An item by what names it; undefined for one the library does not have (any more). */
    find: (ref: RewardRef) => byKey.get(rewardKey(ref)),
    rules,
    categories,
    catalog: catalog.data ?? null,
    error: error || standings.error?.message || catalog.error?.message || '',
  }
}

/** An item's picture: a title's band, a part's icon, or its number when it has no picture. */
export function RewardPicture({
  reward,
  catalog,
  className,
  large = false,
}: {
  reward: Reward
  catalog: Catalog | null
  className?: string
  /** The box is a tile's: a title's band is as wide as it. */
  large?: boolean
}) {
  const box = cn(
    'flex size-13 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-muted',
    className,
  )
  if (reward.title)
    return (
      <span className={cn(box, 'px-1')}>
        <TitleBand
          title={reward.title}
          className={large ? 'w-full max-w-full' : 'max-h-6 max-w-full'}
        />
      </span>
    )
  if (reward.picture && catalog)
    return (
      <span className={box}>
        <img
          {...donImage(donSource(catalog.root, reward.picture))}
          alt=""
          className="size-full object-contain"
        />
      </span>
    )
  return (
    <span className={cn(box, 'text-xs text-muted-foreground')}>
      #{reward.ref.kind === 'don_item' ? reward.ref.id : ''}
    </span>
  )
}

/** The mark of a part that must be owned. */
export function LockMark() {
  const { t } = useTranslation()
  return (
    <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-foreground px-2.5 py-0.5 text-xs font-semibold text-background">
      <LockIcon aria-hidden="true" weight="bold" className="size-3" />
      {t('rewardCentre.locked')}
    </span>
  )
}

/** An item named in a line: its picture, name, and kind and number. */
export function RewardName({
  reward,
  catalog,
  className,
}: {
  reward: Reward
  catalog: Catalog | null
  className?: string
}) {
  const { t } = useTranslation()
  return (
    <span className={cn('inline-flex min-w-0 items-center gap-3', className)}>
      <RewardPicture reward={reward} catalog={catalog} className="size-11" />
      <span className="flex min-w-0 flex-col">
        <span className="truncate font-semibold">{reward.name}</span>
        <span className="truncate text-xs text-muted-foreground">{rewardWhat(t, reward.ref)}</span>
      </span>
    </span>
  )
}

const chip =
  'inline-flex min-h-9 items-center gap-1 rounded-full border px-3.5 text-sm outline-none focus-visible:ring-3 focus-visible:ring-ring/50 aria-pressed:border-foreground aria-pressed:bg-foreground aria-pressed:font-semibold aria-pressed:text-background'

/** The kinds, to narrow a list of items to one. */
export function KindChips({
  all,
  value,
  onChange,
}: {
  all: Reward[]
  value: RewardKind | 'all'
  onChange: (kind: RewardKind | 'all') => void
}) {
  const { t } = useTranslation()
  return (
    <div role="group" aria-label={t('rewardCentre.byKind')} className="flex flex-wrap gap-2">
      <button
        type="button"
        className={chip}
        aria-pressed={value === 'all'}
        onClick={() => onChange('all')}
      >
        {t('rewardCentre.allKinds')}
      </button>
      {rewardKinds.map((kind) => (
        <button
          key={kind}
          type="button"
          className={chip}
          aria-pressed={value === kind}
          onClick={() => onChange(kind)}
        >
          {kindName(t, kind)}
          <span className="opacity-70">{all.filter((item) => item.kind === kind).length}</span>
        </button>
      ))}
    </div>
  )
}

/** How many items a list shows before it asks to show more. */
export const listed = 60

/**
 * Finds items of the library by name or number, to choose them. With `many` the dialog stays
 * open: an item chosen is marked, and choosing it again drops it.
 */
export function RewardSearch({
  title,
  all,
  catalog,
  picked,
  many = false,
  full = false,
  onChoose,
  onDismiss,
}: {
  title: string
  all: Reward[]
  catalog: Catalog | null
  /** The items chosen already. */
  picked: (reward: Reward) => boolean
  many?: boolean
  /** No more can be chosen; what is chosen can still be dropped. */
  full?: boolean
  onChoose: (reward: Reward) => void
  onDismiss: () => void
}) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const [typing, setTyping] = useState(false)
  const [kind, setKind] = useState<RewardKind | 'all'>('all')
  // What must be held first: a part that is anyone's is seldom what is given.
  const found = filterRewards(all, { kind, state: 'all', text }).sort(
    (a, b) => Number(b.locked) - Number(a.locked),
  )
  return (
    <Modal
      title={title}
      onDismiss={onDismiss}
      className="sm:max-w-2xl"
      actions={
        many ? (
          <DialogClose render={<Button type="button" />}>
            {t('rewardCentre.pickedDone')}
          </DialogClose>
        ) : null
      }
    >
      <div className="space-y-3">
        <SearchInput
          value={text}
          onSearch={setText}
          onPendingChange={setTyping}
          label={t('rewardCentre.search')}
          placeholder={t('rewardCentre.searchPlaceholder')}
        />
        <KindChips all={all} value={kind} onChange={setKind} />
        {found.length === 0 ? (
          <p className="py-6 text-center text-sm text-muted-foreground">
            {t('rewardCentre.noMatch')}
          </p>
        ) : (
          <ul className={cn('max-h-96 space-y-1 overflow-y-auto', typing && 'opacity-60')}>
            {found.slice(0, listed).map((reward) => {
              const on = picked(reward)
              return (
                <li key={reward.key}>
                  <button
                    type="button"
                    aria-pressed={many ? on : undefined}
                    disabled={many ? full && !on : on}
                    onClick={() => onChoose(reward)}
                    className="flex w-full items-center gap-3 rounded-xl px-2 py-1.5 text-left outline-none hover:bg-accent focus-visible:bg-accent disabled:opacity-50 aria-pressed:bg-secondary/60"
                  >
                    <RewardName reward={reward} catalog={catalog} className="flex-1" />
                    {reward.kind !== 'title' && reward.locked && <LockMark />}
                    {many && (
                      <span
                        aria-hidden="true"
                        className={cn(
                          'flex size-6 shrink-0 items-center justify-center rounded-full border-2',
                          on && 'border-primary bg-primary text-primary-foreground',
                        )}
                      >
                        {on && <CheckIcon weight="bold" className="size-3.5" />}
                      </span>
                    )}
                  </button>
                </li>
              )
            })}
          </ul>
        )}
        {found.length > listed && (
          <p className="text-xs text-muted-foreground">
            {t('rewardCentre.moreMatch', { n: found.length - listed })}
          </p>
        )}
      </div>
    </Modal>
  )
}
