import { useState } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type { RewardRule } from '@players/api/types'
import type { Catalog } from '@players/don-catalog'
import { LockMark, RewardPicture, useRewardLibrary } from '@players/components/reward-parts'
import {
  blankRule,
  conditionOf,
  ruleFormOf,
  RuleKinds,
  RuleSentence,
  type RuleForm,
} from '@players/components/rule-sentence'
import { Notice } from '@players/notice'
import { ruleKinds } from '@players/reward-rules'
import {
  previewRule,
  rewardKeys,
  rewardPages,
  rewardWhat,
  rulesAddress,
  rulesOf,
  type Reward,
} from '@players/rewards'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
import { Button, buttonVariants } from '@sitekit/components/ui/button'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { cn } from '@sitekit/lib/utils'

const card = 'rounded-3xl bg-card p-5 sm:p-6'

/**
 * /manage/rewards/rule?item=…: what a player has to do for an item to be given by itself,
 * filled in as one sentence; with &rule=<id>, the conditions of that rule to change. Before it
 * is saved the page says how many players meet it already, who are given the item at once.
 */
export function RewardRulePage() {
  const session = useSession()
  const [params] = useSearchParams()
  const library = useRewardLibrary()
  if (session.loading) return null
  if (!session.user?.isAdmin) return <Navigate to="/" replace />
  if (!library.all)
    return library.error ? (
      <Notice>{library.error}</Notice>
    ) : (
      <Skeleton className="h-96 w-full rounded-3xl" />
    )
  const item = library.all.find((reward) => reward.key === params.get('item'))
  if (!item) return <Navigate to={rewardPages.library()} replace />
  const editing = rulesOf(library.rules, item.ref).find(
    (rule) => String(rule.id) === params.get('rule'),
  )
  // A rule named that is not there (deleted meanwhile): back to the item.
  if (params.get('rule') && !editing) return <Navigate to={rewardPages.library(item.key)} replace />
  const kind = ruleKinds.find((name) => name === params.get('kind'))
  return (
    <RuleEditor
      key={`${item.key}:${editing?.id ?? ''}`}
      item={item}
      editing={editing ?? null}
      start={kind ? { ...blankRule, kind } : blankRule}
      categories={library.categories}
      catalog={library.catalog}
    />
  )
}

function RuleEditor({
  item,
  editing,
  start,
  categories,
  catalog,
}: {
  item: Reward
  editing: RewardRule | null
  start: RuleForm
  categories: Parameters<typeof conditionOf>[1]
  catalog: Catalog | null
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const session = useSession()
  const navigate = useNavigate()
  const { busy, run } = useRun()
  const [form, setForm] = useState<RuleForm>(editing ? ruleFormOf(editing, language) : start)
  const [error, setError] = useState('')
  const { condition, missing } = conditionOf(form, categories)
  // What saving would do is asked of the item's own preview; a rule being changed is asked as a
  // new one would be, which counts those it gave already among the players it would give.
  const preview = useQuery({
    queryKey: rewardKeys.rulePreview(item.key, condition),
    queryFn: ({ signal }) => previewRule(item.ref, condition!, session.csrfToken, signal),
    enabled: !!condition,
    placeholderData: keepPreviousData,
    staleTime: 0,
  })
  const counts = condition ? preview.data : undefined
  const save = async () => {
    if (!condition) return
    const failure = await run(
      () =>
        api<{ granted: number }>(
          editing ? endpoints.adminRule(editing.id) : rulesAddress(item.ref),
          jsonRequest(editing ? 'PUT' : 'POST', condition, session.csrfToken),
        ),
      (result) => t(editing ? 'rules.updated' : 'rules.added', { n: result.granted }),
      true,
    )
    setError(failure)
    if (!failure) void navigate(rewardPages.library(item.key))
  }
  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center gap-x-5 gap-y-3">
        <RewardPicture reward={item} catalog={catalog} className="size-18 rounded-2xl bg-card" />
        <div className="min-w-0 flex-1 basis-72 space-y-1.5">
          <p className="text-sm">
            <Link to={rewardPages.library(item.key)} className="text-link hover:underline">
              {t('shell.rewardCentre')}
            </Link>
          </p>
          <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">
            {t(editing ? 'rewardCentre.ruleEdit' : 'rewardCentre.ruleFor', { item: item.name })}
          </h1>
          <p className="flex flex-wrap items-center gap-2 text-muted-foreground">
            {rewardWhat(t, item.ref)}
            {item.kind !== 'title' && item.locked && <LockMark />}
            <span>{t('rewardCentre.ruleIntro')}</span>
          </p>
        </div>
      </header>
      {item.kind !== 'title' && !item.locked && <Notice>{t('rewardCentre.ruleAnyone')}</Notice>}
      <div className="flex flex-wrap items-start gap-6">
        <section
          aria-labelledby="rule-kind"
          className={cn(card, 'flex w-full max-w-xs min-w-0 flex-1 basis-64 flex-col gap-3')}
        >
          <h2 id="rule-kind" className="px-1 text-lg font-semibold">
            {t('rewardCentre.did')}
          </h2>
          <RuleKinds
            labelledBy="rule-kind"
            value={form.kind}
            onChange={(kind) => setForm({ ...form, kind })}
          />
        </section>
        <div className="flex min-w-0 flex-[999] basis-[32rem] flex-col gap-4">
          <section aria-labelledby="rule-sentence" className={cn(card, 'flex flex-col gap-4')}>
            <h2 id="rule-sentence" className="text-sm font-medium text-muted-foreground">
              {t('rules.kind')}
            </h2>
            <RuleSentence form={form} onChange={setForm} categories={categories} item={item.name} />
          </section>
          <section aria-labelledby="rule-then" className={cn(card, 'flex flex-col gap-4')}>
            <h2 id="rule-then" className="text-xl font-semibold">
              {t('rewardCentre.onSave')}
            </h2>
            {error && <Notice>{error}</Notice>}
            <div className="grid grid-cols-[repeat(auto-fit,minmax(min(15rem,100%),1fr))] gap-3">
              <div
                className={cn('rounded-2xl bg-muted p-4', preview.isFetching && 'opacity-60')}
                data-testid="rule-preview"
              >
                <p className="text-sm text-muted-foreground">{t('rewardCentre.now')}</p>
                {missing ? (
                  <p className="mt-1 text-lg font-semibold">{t(`rules.missing.${missing}`)}</p>
                ) : preview.error && !counts ? (
                  <p className="mt-1 font-medium text-destructive">{preview.error.message}</p>
                ) : !counts ? (
                  <Skeleton className="mt-2 h-7 w-40" />
                ) : (
                  <>
                    <p className="mt-1 text-lg font-semibold">
                      {t('rewardCentre.givenAtOnce', { count: counts.giving, n: counts.giving })}
                    </p>
                    <p className="mt-1 text-sm text-muted-foreground">
                      {t('rewardCentre.meetNow', {
                        n: counts.meeting,
                        held: counts.meeting - counts.giving,
                      })}
                    </p>
                  </>
                )}
              </div>
              <div className="rounded-2xl bg-muted p-4">
                <p className="text-sm text-muted-foreground">{t('rewardCentre.after')}</p>
                <p className="mt-1 text-lg font-semibold">{t('rewardCentre.oncePerPlayer')}</p>
                <p className="mt-1 text-sm text-muted-foreground">{t('rewardCentre.ruleKeeps')}</p>
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-3 pt-1">
              <Button
                size="lg"
                className="rounded-full px-7"
                disabled={busy || !condition || preview.isFetching}
                aria-describedby={missing ? 'rule-missing' : undefined}
                onClick={() => void save()}
              >
                {t(editing ? 'rules.save' : 'rewardCentre.saveRule')}
              </Button>
              <Link
                to={rewardPages.library(item.key)}
                className={buttonVariants({ variant: 'ghost' })}
              >
                {t('rules.cancel')}
              </Link>
              {missing && (
                <span id="rule-missing" className="text-sm font-medium text-destructive">
                  {t('rewardCentre.oneStep')}
                  {t(`rules.missing.${missing}`)}
                </span>
              )}
            </div>
          </section>
        </div>
      </div>
    </div>
  )
}
