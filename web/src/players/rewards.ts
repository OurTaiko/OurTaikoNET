// The reward centre's own reading and reckoning (the backend's package grants): what can be
// given (the public titles and the parts of the 3D Don) as one library, how each stands, who
// holds it and what the managers gave.
import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type {
  GrantAudience,
  GrantPreview,
  GrantReceiver,
  ListedTitle,
  RewardGrant,
  RewardGrantPage,
  RewardHolderPage,
  RewardRef,
  RewardRule,
  RewardStanding,
  RuleCondition,
} from '@players/api/types'
import type { Catalog } from '@players/don-catalog'
import { titleName } from '@players/dan'
import { playerKeys } from '@players/queries'
import { donItemName, type DonCatalogFile, type DonPartKind } from '@sitekit/don3d'

export const donParts: DonPartKind[] = ['cos', 'head', 'body', 'puchi', 'paint', 'background']

/** The kinds the library is sorted into: the titles, and each kind of part. */
export type RewardKind = 'title' | DonPartKind
export const rewardKinds: RewardKind[] = ['title', ...donParts]

/** An item's key, as the backend names it: `title:<id>` or `don:<part>:<number>`. */
export const rewardKey = (ref: RewardRef) =>
  ref.kind === 'title' ? `title:${ref.titleId}` : `don:${ref.part}:${ref.id}`

/** The item a key names, or null when it names none. */
export function rewardOfKey(key: string): RewardRef | null {
  if (key.startsWith('title:') && key.length > 6) return { kind: 'title', titleId: key.slice(6) }
  const [don, part, number, ...more] = key.split(':')
  const id = Number(number)
  if (don !== 'don' || more.length > 0 || !donParts.includes(part as DonPartKind)) return null
  if (!/^[1-9]\d*$/.test(number ?? '')) return null
  return { kind: 'don_item', part: part as DonPartKind, id }
}

export const sameReward = (a: RewardRef, b: RewardRef) => rewardKey(a) === rewardKey(b)

/** An item of the library, with what the page shows of it. */
export type Reward = {
  ref: RewardRef
  key: string
  kind: RewardKind
  name: string
  /** A title, to draw its band. */
  title?: ListedTitle
  /** A part's picture: its icon, or the file itself when that is a picture. */
  picture?: DonCatalogFile
  /** Only a part can be anyone's: a title is always held. */
  locked: boolean
  holders: number
  rules: number
}

/**
 * Everything that can be given: the public titles, then every part of the Don that has a number
 * (none and taken-off are not items), each with how it stands. A part the standings do not name
 * is anyone's and nobody was given it.
 */
export function rewardLibrary(
  titles: ListedTitle[],
  catalog: Catalog | null,
  standings: RewardStanding[],
  language: string,
): Reward[] {
  const standing = new Map(standings.map((s) => [rewardKey(s), s]))
  const stands = (key: string) => standing.get(key) ?? { holders: 0, rules: 0, locked: false }
  const out: Reward[] = titles
    .filter((title) => title.visibility === 'public')
    .map((title) => {
      const ref: RewardRef = { kind: 'title', titleId: title.id }
      const s = stands(rewardKey(ref))
      return {
        ref,
        key: rewardKey(ref),
        kind: 'title',
        name: titleName(title, language),
        title,
        locked: true,
        holders: s.holders,
        rules: s.rules,
      }
    })
  for (const part of donParts) {
    for (const item of catalog?.items[part] ?? []) {
      if (item.id <= 0) continue
      const ref: RewardRef = { kind: 'don_item', part, id: item.id }
      const s = stands(rewardKey(ref))
      out.push({
        ref,
        key: rewardKey(ref),
        kind: part,
        name: donItemName(item, language, item.id),
        picture: item.icon ?? (part === 'puchi' || part === 'paint' ? item.file : undefined),
        locked: s.locked,
        holders: s.holders,
        rules: s.rules,
      })
    }
  }
  return out
}

/**
 * How an item stands, to narrow the library by: `held` must be held to be used (every title, and
 * the locked parts), `open` is a part that is anyone's, `ruled` is given by a rule, and `stuck`
 * must be held but nobody holds it and no rule gives it, so no player can come by it.
 */
export const rewardStates = ['held', 'ruled', 'stuck', 'open', 'all'] as const
export type RewardState = (typeof rewardStates)[number]

export const inState = (item: Reward, state: RewardState) =>
  state === 'all' ||
  (state === 'held' && item.locked) ||
  (state === 'open' && !item.locked) ||
  (state === 'ruled' && item.rules > 0) ||
  (state === 'stuck' && item.locked && item.holders === 0 && item.rules === 0)

export type LibraryFilter = {
  kind: RewardKind | 'all'
  state: RewardState
  text: string
}

/** The items a filter leaves: of a kind, standing a way, with the words in their name. */
export function filterRewards(all: Reward[], filter: LibraryFilter): Reward[] {
  const text = filter.text.trim().toLowerCase()
  return all.filter(
    (item) =>
      (filter.kind === 'all' || item.kind === filter.kind) &&
      inState(item, filter.state) &&
      (!text ||
        item.name.toLowerCase().includes(text) ||
        item.key.toLowerCase().includes(text) ||
        (item.ref.kind === 'don_item' && String(item.ref.id) === text)),
  )
}

/** How many items one grant may give (the backend's limit). */
export const maxGrantItems = 20

/**
 * The items between two of a list, both included, in the list's order: what a click with Shift
 * held chooses. Only `to` when `from` is not in the list.
 */
export function rewardRange(shown: Reward[], from: string, to: string): Reward[] {
  const a = shown.findIndex((item) => item.key === from)
  const b = shown.findIndex((item) => item.key === to)
  if (b < 0) return []
  if (a < 0) return [shown[b]!]
  return shown.slice(Math.min(a, b), Math.max(a, b) + 1)
}

/** A kind's name, and an item's kind and number in words ("小伙伴 10000 号", "称号"). */
export const kindName = (t: TFunction, kind: RewardKind) =>
  kind === 'title' ? t('rewardCentre.kinds.title') : t(`don.kinds.${kind}`)
export const rewardWhat = (t: TFunction, ref: RewardRef) =>
  ref.kind === 'title'
    ? t('rewardCentre.kinds.title')
    : t('rewardCentre.partNumber', { part: t(`don.kinds.${ref.part}`), id: ref.id })

/** The rules that give an item. */
export const rulesOf = (rules: RewardRule[], ref: RewardRef) =>
  rules.filter((rule) =>
    ref.kind === 'title'
      ? rule.item === 'title' && rule.titleId === ref.titleId
      : rule.item === 'don_item' && rule.donPart === ref.part && rule.donItem === ref.id,
  )

const holdersQuery = (ref: RewardRef, text: string, page: number) => {
  const query = new URLSearchParams(
    ref.kind === 'title'
      ? { kind: ref.kind, titleId: ref.titleId }
      : { kind: ref.kind, part: ref.part, id: String(ref.id) },
  )
  if (text) query.set('q', text)
  query.set('page', String(page))
  return query.toString()
}

export const rewardKeys = {
  all: () => [...playerKeys.all(), 'rewards'] as const,
  standings: () => [...rewardKeys.all(), 'standings'] as const,
  holders: (key: string, text: string, page: number) =>
    [...rewardKeys.all(), 'holders', key, text, page] as const,
  grants: (page: number) => [...rewardKeys.all(), 'grants', page] as const,
  receivers: (id: number) => [...rewardKeys.all(), 'receivers', id] as const,
  preview: (body: unknown) => [...rewardKeys.all(), 'preview', body] as const,
  rulePreview: (key: string, condition: unknown) =>
    [...rewardKeys.all(), 'rule-preview', key, condition] as const,
}

export const rewardQueries = {
  standings: () =>
    queryOptions({
      queryKey: rewardKeys.standings(),
      queryFn: ({ signal }) =>
        api<{ items: RewardStanding[] }>(endpoints.adminRewards, { signal }).then((a) => a.items),
    }),
  holders: (ref: RewardRef, text: string, page: number) =>
    queryOptions({
      queryKey: rewardKeys.holders(rewardKey(ref), text, page),
      queryFn: ({ signal }) =>
        api<RewardHolderPage>(endpoints.adminRewardHolders(holdersQuery(ref, text, page)), {
          signal,
        }),
      placeholderData: keepPreviousData,
    }),
  grants: (page: number) =>
    queryOptions({
      queryKey: rewardKeys.grants(page),
      queryFn: ({ signal }) =>
        api<RewardGrantPage>(endpoints.adminRewardGrantsPage(page), { signal }),
      placeholderData: keepPreviousData,
    }),
  receivers: (id: number) =>
    queryOptions({
      queryKey: rewardKeys.receivers(id),
      queryFn: ({ signal }) =>
        api<{ players: GrantReceiver[] }>(endpoints.adminRewardGrantPlayers(id), { signal }).then(
          (a) => a.players,
        ),
    }),
}

/** What a grant would do, asked before it is made. */
export const previewGrant = (
  items: RewardRef[],
  audience: GrantAudience,
  csrfToken: string,
  signal?: AbortSignal,
) =>
  api<GrantPreview>(endpoints.adminRewardGrantPreview, {
    ...jsonRequest('POST', { items, audience }, csrfToken),
    signal,
  })

/** What making a rule for an item would do at once, asked before it is made. */
export const previewRule = (
  ref: RewardRef,
  condition: RuleCondition,
  csrfToken: string,
  signal?: AbortSignal,
) =>
  api<{ meeting: number; giving: number }>(
    ref.kind === 'title'
      ? endpoints.adminTitleRulePreview(ref.titleId)
      : endpoints.adminDonRulePreview(ref.part, ref.id),
    { ...jsonRequest('POST', condition, csrfToken), signal },
  )

/** Where a rule for an item is made (POST). */
export const rulesAddress = (ref: RewardRef) =>
  ref.kind === 'title'
    ? endpoints.adminTitleRules(ref.titleId)
    : endpoints.adminDonRules(ref.part, ref.id)

/**
 * What the history hands the grant page (as the navigation's state) to give once more: the
 * grant whose items, audience, note and notice the page starts from.
 */
export type GrantAgain = { again: RewardGrant }

/** The pages of the reward centre. */
export const rewardPages = {
  library: (key?: string) =>
    key ? `/manage/rewards?item=${encodeURIComponent(key)}` : '/manage/rewards',
  history: '/manage/rewards?tab=history',
  grant: (keys: string[]) =>
    keys.length > 0
      ? `/manage/rewards/grant?items=${keys.map(encodeURIComponent).join(',')}`
      : '/manage/rewards/grant',
  rule: (key: string, rule?: number) =>
    `/manage/rewards/rule?item=${encodeURIComponent(key)}${rule ? `&rule=${rule}` : ''}`,
}

/**
 * The player IDs in a pasted text: every run of 32 hex digits, once each, in the order they come.
 * Whatever else is in the text (names, commas, lines) is passed over.
 */
export const pastedPlayers = (text: string) => [
  ...new Set(text.toLowerCase().match(/(?<![0-9a-f])[0-9a-f]{32}(?![0-9a-f])/g) ?? []),
]
