import { useState } from 'react'
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { CheckIcon, PlusIcon, XIcon } from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type { GrantAudience, RewardRef } from '@players/api/types'
import {
  LockMark,
  RewardName,
  RewardPicture,
  RewardSearch,
  useRewardLibrary,
} from '@players/components/reward-parts'
import {
  blankRule,
  conditionOf,
  ruleFormOfCondition,
  RuleKinds,
  RuleSentence,
  type RuleForm,
} from '@players/components/rule-sentence'
import { Notice } from '@players/notice'
import {
  maxGrantItems,
  pastedPlayers,
  previewGrant,
  rewardKeys,
  rewardOfKey,
  rewardPages,
  rewardQueries,
  rulesAddress,
  type GrantAgain,
  type Reward,
} from '@players/rewards'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
import type { PublicUser } from '@sitekit/api/types'
import { UserSearch } from '@sitekit/collaborations'
import { Button, buttonVariants } from '@sitekit/components/ui/button'
import { Input } from '@sitekit/components/ui/input'
import { Label } from '@sitekit/components/ui/label'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { Textarea } from '@sitekit/components/ui/textarea'
import { UserAvatar } from '@sitekit/components/user-avatar'
import { cn } from '@sitekit/lib/utils'

const card = 'rounded-3xl bg-card p-5 sm:p-6'
const audiences = ['players', 'everyone', 'holders', 'condition'] as const
type AudienceKind = (typeof audiences)[number]
const maxPlayers = 500
/** A player chosen: what the page shows of them. */
type Chosen = Pick<PublicUser, 'id' | 'nickname' | 'avatarPath'>

/**
 * /manage/rewards/grant: what to give (several items at once), to whom, and what the players
 * are told. Beside it the page says what confirming will do, counted by the server, before
 * anything is given. The items chosen are in the address (?items=). Come to from a grant of
 * the history ("give again"), the page starts filled in as that grant was.
 */
export function RewardGrantPage() {
  const { t } = useTranslation()
  const session = useSession()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const library = useRewardLibrary()
  const { busy, run } = useRun()
  const again = (useLocation().state as GrantAgain | null)?.again
  const [kind, setKind] = useState<AudienceKind>(again?.audience ?? 'players')
  // null: nobody was chosen or dropped here yet, so the players are those of the grant given again.
  const [picked, setPlayers] = useState<Chosen[] | null>(null)
  const [pasted, setPasted] = useState('')
  const [pasting, setPasting] = useState(false)
  const [ofRef, setOf] = useState<RewardRef | null>(again?.audienceDetail.item ?? null)
  const [rule, setRule] = useState<RuleForm>(() =>
    again?.audienceDetail.condition
      ? ruleFormOfCondition(again.audienceDetail.condition)
      : blankRule,
  )
  const [notify, setNotify] = useState(again?.notify ?? true)
  const [note, setNote] = useState(again?.note ?? '')
  const before = useQuery({
    ...rewardQueries.receivers(again?.id ?? 0),
    enabled: again?.audience === 'players' && !!session.user?.isAdmin,
  })
  const players: Chosen[] = picked ?? before.data ?? []
  const of = ofRef ? (library.find(ofRef) ?? null) : null
  const [later, setLater] = useState(false)
  const [finding, setFinding] = useState<'item' | 'holders' | null>(null)

  const keys = (params.get('items') ?? '').split(',').filter(Boolean)
  const refs = keys.map(rewardOfKey).filter((ref): ref is RewardRef => ref !== null)
  const chosen = library.all
    ? refs.map(library.find).filter((item): item is Reward => item !== undefined)
    : []
  const choose = (items: Reward[]) =>
    setParams(items.length > 0 ? { items: items.map((item) => item.key).join(',') } : {}, {
      replace: true,
    })

  const named = [...new Set([...players.map((player) => player.id), ...pastedPlayers(pasted)])]
  const condition = conditionOf(rule, library.categories)
  const audience: GrantAudience | null =
    kind === 'players'
      ? named.length > 0 && named.length <= maxPlayers
        ? { kind, players: named }
        : null
      : kind === 'everyone'
        ? { kind }
        : kind === 'holders'
          ? of && { kind, item: of.ref }
          : condition.condition && { kind, condition: condition.condition }
  const items = chosen.map((item) => item.ref)
  const body = audience && items.length > 0 ? { items, audience } : null
  const preview = useQuery({
    queryKey: rewardKeys.preview(body),
    queryFn: ({ signal }) => previewGrant(items, audience!, session.csrfToken, signal),
    enabled: !!body && !!session.user?.isAdmin,
    placeholderData: keepPreviousData,
    staleTime: 0,
  })

  if (session.loading) return null
  if (!session.user?.isAdmin) return <Navigate to="/" replace />
  if (!library.all)
    return library.error ? (
      <Notice>{library.error}</Notice>
    ) : (
      <Skeleton className="h-96 w-full rounded-3xl" />
    )

  const counts = body ? preview.data : undefined
  const total = counts?.items.reduce((sum, item) => sum + item.give, 0) ?? 0
  // "Later players too" is a rule for those who sign in on the website: only what everyone is
  // given now can be everyone's later.
  const alsoLater = later && kind === 'everyone'
  const give = async () => {
    if (!body) return
    const failure = await run(
      async () => {
        const made = await api<{ id: number; given: number[] }>(
          endpoints.adminRewardGrants,
          jsonRequest('POST', { ...body, notify, note: note.trim() }, session.csrfToken),
        )
        if (alsoLater)
          for (const item of chosen) {
            // A rule there is already is no failure: the item is given later either way.
            await api(
              rulesAddress(item.ref),
              jsonRequest('POST', { kind: 'site_login' }, session.csrfToken),
            ).catch((e: unknown) => {
              if ((e as { code?: string }).code !== 'RULE_EXISTS') throw e
            })
          }
        return made
      },
      (made) => t('rewardCentre.granted', { n: made.given.reduce((sum, count) => sum + count, 0) }),
    )
    if (!failure) void navigate(rewardPages.history)
  }
  const radio = (name: AudienceKind) => (
    <button
      key={name}
      type="button"
      role="radio"
      aria-checked={kind === name}
      onClick={() => setKind(name)}
      className="inline-flex min-h-11 items-center gap-2 rounded-full border-2 px-4 font-medium outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-checked:border-primary aria-checked:bg-secondary/50 aria-checked:font-semibold"
    >
      {kind === name && (
        <CheckIcon aria-hidden="true" weight="bold" className="size-4 text-primary" />
      )}
      {t(`rewardCentre.audience.${name}`)}
    </button>
  )
  return (
    <div className="space-y-6">
      <header className="space-y-1.5">
        <p className="text-sm">
          <Link to={rewardPages.library()} className="text-link hover:underline">
            {t('shell.rewardCentre')}
          </Link>
        </p>
        <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">
          {t('rewardCentre.grant')}
        </h1>
        <p className="max-w-prose text-muted-foreground">
          {t(again ? 'rewardCentre.againIntro' : 'rewardCentre.grantIntro')}
        </p>
      </header>
      <div className="flex flex-wrap items-start gap-6">
        <div className="flex min-w-0 flex-[999] basis-[34rem] flex-col gap-4">
          <section aria-labelledby="grant-what" className={cn(card, 'flex flex-col gap-3.5')}>
            <h2 id="grant-what" className="text-xl font-semibold">
              {t('rewardCentre.what')}
            </h2>
            <div className="flex flex-wrap items-center gap-2.5">
              {chosen.map((item) => (
                <span
                  key={item.key}
                  className="inline-flex max-w-full items-center gap-2.5 rounded-full border bg-secondary/40 py-1.5 pr-1.5 pl-2"
                >
                  <RewardPicture
                    reward={item}
                    catalog={library.catalog}
                    className="size-9 rounded-full"
                  />
                  <span className="truncate font-semibold">{item.name}</span>
                  {item.kind !== 'title' && !item.locked && (
                    <span className="text-xs text-muted-foreground">
                      {t('rewardCentre.anyoneShort')}
                    </span>
                  )}
                  <button
                    type="button"
                    aria-label={t('rewardCentre.dropItem', { name: item.name })}
                    onClick={() => choose(chosen.filter((other) => other.key !== item.key))}
                    className="flex size-9 items-center justify-center rounded-full text-muted-foreground outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
                  >
                    <XIcon aria-hidden="true" weight="bold" className="size-4" />
                  </button>
                </span>
              ))}
              <Button
                variant="outline"
                className="min-h-12 rounded-full border-dashed"
                disabled={chosen.length >= maxGrantItems}
                onClick={() => setFinding('item')}
              >
                <PlusIcon aria-hidden="true" />
                {chosen.length === 0 ? t('rewardCentre.chooseItem') : t('rewardCentre.oneMore')}
              </Button>
            </div>
            <p className="text-sm text-muted-foreground">{t('rewardCentre.whatHint')}</p>
          </section>

          <section aria-labelledby="grant-who" className={cn(card, 'flex flex-col gap-4')}>
            <h2 id="grant-who" className="text-xl font-semibold">
              {t('rewardCentre.who')}
            </h2>
            <div role="radiogroup" aria-labelledby="grant-who" className="flex flex-wrap gap-2">
              {audiences.map(radio)}
            </div>
            <p className="-mt-1 max-w-prose text-sm text-muted-foreground">
              {t(`rewardCentre.audienceHint.${kind}`)}
            </p>

            {kind === 'players' && (
              <div className="grid gap-5 lg:grid-cols-2">
                <div className="space-y-3">
                  <UserSearch
                    pressed={(id) => players.some((player) => player.id === id)}
                    note={() => null}
                    onChoose={(user) =>
                      setPlayers(
                        players.some((player) => player.id === user.id)
                          ? players.filter((player) => player.id !== user.id)
                          : [...players, user],
                      )
                    }
                  />
                </div>
                <div className="space-y-3">
                  <p className="font-medium">
                    {t('rewardCentre.chosenPlayers', { count: named.length, n: named.length })}
                  </p>
                  {named.length > maxPlayers && (
                    <Notice>{t('rewardCentre.tooMany', { n: maxPlayers })}</Notice>
                  )}
                  <ul className="flex flex-wrap gap-2">
                    {players.map((player) => (
                      <li
                        key={player.id}
                        className="inline-flex items-center gap-2 rounded-full border py-1 pr-1 pl-1.5"
                      >
                        <UserAvatar
                          nickname={player.nickname || '?'}
                          avatarPath={player.avatarPath}
                          className="size-7"
                        />
                        <span className="max-w-40 truncate text-sm font-medium">
                          {player.nickname || t('profile.unknownPlayer')}
                        </span>
                        <button
                          type="button"
                          aria-label={t('rewardCentre.dropItem', {
                            name: player.nickname || t('profile.unknownPlayer'),
                          })}
                          onClick={() => setPlayers(players.filter((p) => p.id !== player.id))}
                          className="flex size-8 items-center justify-center rounded-full text-muted-foreground outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
                        >
                          <XIcon aria-hidden="true" weight="bold" className="size-3.5" />
                        </button>
                      </li>
                    ))}
                  </ul>
                  {pasting ? (
                    <div className="space-y-2">
                      <Label htmlFor="grant-pasted">{t('rewardCentre.paste')}</Label>
                      <Textarea
                        id="grant-pasted"
                        className="min-h-24 font-mono text-xs"
                        spellCheck={false}
                        value={pasted}
                        onChange={(e) => setPasted(e.target.value)}
                      />
                      <p className="text-xs text-muted-foreground">
                        {t('rewardCentre.pasteHint', { n: pastedPlayers(pasted).length })}
                      </p>
                    </div>
                  ) : (
                    <Button variant="ghost" size="sm" onClick={() => setPasting(true)}>
                      {t('rewardCentre.paste')}
                    </Button>
                  )}
                </div>
              </div>
            )}

            {kind === 'holders' && (
              <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-muted p-4">
                {of ? (
                  <RewardName reward={of} catalog={library.catalog} />
                ) : (
                  <span className="text-muted-foreground">{t('rewardCentre.holdersOfNone')}</span>
                )}
                <Button variant="outline" className="ml-auto" onClick={() => setFinding('holders')}>
                  {of ? t('rewardCentre.another') : t('rewardCentre.chooseItem')}
                </Button>
              </div>
            )}

            {kind === 'condition' && (
              <div className="flex flex-wrap items-start gap-5 rounded-2xl bg-muted p-4">
                <div className="w-full max-w-64 min-w-0 flex-1 basis-52">
                  <p id="grant-condition" className="mb-2 px-1 text-sm font-medium">
                    {t('rewardCentre.did')}
                  </p>
                  <RuleKinds
                    labelledBy="grant-condition"
                    value={rule.kind}
                    onChange={(next) => setRule({ ...rule, kind: next })}
                  />
                </div>
                <div className="min-w-0 flex-[3] basis-72 space-y-2">
                  <RuleSentence form={rule} onChange={setRule} categories={library.categories} />
                  {condition.missing && (
                    <p className="text-sm font-medium text-destructive">
                      {t(`rules.missing.${condition.missing}`)}
                    </p>
                  )}
                  <p className="text-sm text-muted-foreground">{t('rewardCentre.conditionNow')}</p>
                </div>
              </div>
            )}

            {kind === 'everyone' && (
              <label className="flex min-h-11 items-start gap-3 rounded-2xl bg-muted p-4">
                <input
                  type="checkbox"
                  className="mt-0.5 size-5 accent-primary"
                  checked={later}
                  onChange={(e) => setLater(e.target.checked)}
                />
                <span>
                  <span className="font-medium">{t('rewardCentre.later')}</span>
                  <br />
                  <span className="text-sm text-muted-foreground">
                    {t('rewardCentre.laterHint')}
                  </span>
                </span>
              </label>
            )}
          </section>

          <section aria-labelledby="grant-told" className={cn(card, 'flex flex-col gap-3.5')}>
            <h2 id="grant-told" className="text-xl font-semibold">
              {t('rewardCentre.told')}
            </h2>
            <label className="flex min-h-11 items-start gap-3">
              <input
                type="checkbox"
                className="mt-0.5 size-5 accent-primary"
                checked={notify}
                onChange={(e) => setNotify(e.target.checked)}
              />
              <span>
                <span className="font-medium">{t('rewardCentre.notify')}</span>
                <br />
                <span className="text-sm text-muted-foreground">
                  {t('rewardCentre.notifyHint')}
                </span>
              </span>
            </label>
            <Label htmlFor="grant-note">{t('rewardCentre.note')}</Label>
            <Input
              id="grant-note"
              maxLength={200}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder={t('rewardCentre.notePlaceholder')}
            />
          </section>
        </div>

        <aside
          aria-label={t('rewardCentre.confirm')}
          className="flex w-full max-w-md min-w-0 flex-1 basis-80 flex-col gap-4 rounded-3xl bg-foreground p-6 text-background sm:p-7 lg:sticky lg:top-24"
        >
          <p className="text-sm opacity-80">{t('rewardCentre.afterConfirm')}</p>
          {!body ? (
            <p className="text-lg font-semibold">
              {chosen.length === 0
                ? t('rewardCentre.needItem')
                : t(`rewardCentre.needAudience.${kind}`)}
            </p>
          ) : preview.error && !counts ? (
            <p className="font-medium">{preview.error.message}</p>
          ) : !counts ? (
            <Skeleton className="h-24 w-full rounded-2xl opacity-30" />
          ) : (
            <div
              className={cn('flex flex-col gap-4', preview.isFetching && 'opacity-60')}
              data-testid="grant-preview"
            >
              <p className="text-sm opacity-80">
                {t('rewardCentre.audienceIs', { n: counts.players })}
              </p>
              <ul className="flex flex-col gap-3">
                {chosen.map((item, n) => {
                  const count = counts.items[n]
                  if (!count) return null
                  return (
                    <li key={item.key} className="flex items-baseline gap-3">
                      <span className="min-w-16 shrink-0 text-2xl leading-tight font-bold tabular-nums">
                        {t('rewardCentre.people', { count: count.give, n: count.give })}
                      </span>
                      <span className="flex min-w-0 flex-col">
                        <span className="font-medium">
                          {t('rewardCentre.willGet', { item: item.name })}
                        </span>
                        {count.skip > 0 && (
                          <span className="text-sm opacity-80">
                            {t('rewardCentre.skipped', { n: count.skip })}
                          </span>
                        )}
                      </span>
                    </li>
                  )
                })}
              </ul>
              <ul className="flex flex-col gap-1.5 text-sm opacity-90">
                <li>{t(notify ? 'rewardCentre.willTell' : 'rewardCentre.willNotTell')}</li>
                {alsoLater && <li>{t('rewardCentre.willRule')}</li>}
                <li>{t('rewardCentre.canRevoke')}</li>
              </ul>
            </div>
          )}
          <Button
            size="lg"
            className="min-h-14 rounded-full text-base font-bold"
            disabled={busy || !counts || total === 0 || preview.isFetching}
            onClick={() => void give()}
          >
            {counts && total === 0
              ? t('rewardCentre.nothingToGive')
              : t('rewardCentre.confirmGrant')}
          </Button>
          <Link
            to={rewardPages.library(chosen[0]?.key)}
            className={cn(
              buttonVariants({ variant: 'link' }),
              'self-center text-background underline',
            )}
          >
            {t('rewardCentre.back')}
          </Link>
        </aside>
      </div>
      {finding && (
        <RewardSearch
          title={
            finding === 'item' ? t('rewardCentre.chooseItem') : t('rewardCentre.holdersOfTitle')
          }
          all={library.all}
          catalog={library.catalog}
          many={finding === 'item'}
          full={chosen.length >= maxGrantItems}
          picked={(item) =>
            finding === 'item'
              ? chosen.some((other) => other.key === item.key)
              : item.key === of?.key
          }
          onDismiss={() => setFinding(null)}
          onChoose={(item) => {
            if (finding === 'item')
              choose(
                chosen.some((other) => other.key === item.key)
                  ? chosen.filter((other) => other.key !== item.key)
                  : [...chosen, item],
              )
            else {
              setOf(item.ref)
              setFinding(null)
            }
          }}
        />
      )}
      {chosen.some((item) => item.kind !== 'title' && !item.locked) && (
        <p className="flex max-w-prose items-center gap-2 text-sm text-muted-foreground">
          <LockMark />
          {t('rewardCentre.anyoneWarning')}
        </p>
      )}
    </div>
  )
}
