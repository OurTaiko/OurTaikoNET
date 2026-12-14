// A player's 3D Don (the one OurTaikoPlay draws for them): a live preview for everyone, and for the
// player themself the dressing room, in tabs: the outfit (a whole costume, or a head and a body),
// the puchichara and the makeup; below them the three colours, picked from the catalog's icons and saved to their profile (PUT /me/don). The
// models come from the public bucket's 3dchara folder, which the catalog names by
// path under the distribution root.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { ArrowCounterClockwiseIcon } from '@phosphor-icons/react'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import type { Catalog } from '@players/don-catalog'
import { useDonItems } from '@players/don-items'
import { ruleText } from '@players/reward-rules'
import { LockSimpleIcon } from '@phosphor-icons/react'
import { Notice } from '@players/notice'
import { donCatalogQuery, playerQueries, type DonAnswer } from '@players/queries'
import { useSession } from '@players/session'
import { queryClient } from '@sitekit/query/client'
import { Button } from '@sitekit/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@sitekit/components/ui/card'
import { Input } from '@sitekit/components/ui/input'
import { Skeleton } from '@sitekit/components/ui/skeleton'
import { Slider } from '@sitekit/components/ui/slider'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@sitekit/components/ui/tabs'
import { cn } from '@sitekit/lib/utils'
import {
  DonPreview,
  catalogItem,
  donImage,
  donItemName,
  donSource,
  donRestBpm,
  type DonCatalog,
  type DonLook,
  type DonMotionName,
  type DonPartKind,
} from '@sitekit/don3d'

// The motions the preview offers, in the order they are shown.
const motions = [
  'Normal',
  'Combo',
  'Sabi',
  'SelectLoop',
  'EntryLoop',
  'FullCombo',
  'Miss',
] as const satisfies readonly DonMotionName[]

const colorKeys = ['body', 'face', 'rim'] as const

// The tempos the preview can be set to: the Don's motions and an animated puchichara follow it.
export const previewBpmRange = { min: 30, max: 400 } as const

/** A typed tempo the preview takes: a number in previewBpmRange, rounded; null otherwise. */
export function previewBpm(text: string): number | null {
  const value = Number(text.trim())
  if (!text.trim() || !Number.isFinite(value)) return null
  const rounded = Math.round(value)
  return rounded >= previewBpmRange.min && rounded <= previewBpmRange.max ? rounded : null
}

// The preview's tempo: dragged on a slider or typed. A typed number shows as it is typed and takes
// effect once it is a tempo the range allows; leaving the field puts back the one in effect.
function BpmControl({ bpm, onChange }: { bpm: number; onChange: (bpm: number) => void }) {
  const { t } = useTranslation()
  const [text, setText] = useState(String(bpm))
  const [typing, setTyping] = useState(false)
  const shown = typing ? text : String(bpm)
  return (
    <div className="flex items-center gap-3">
      <span className="shrink-0 text-sm font-medium">{t('don.bpm')}</span>
      <Slider
        className="flex-1"
        aria-label={t('don.bpm')}
        value={[bpm]}
        min={previewBpmRange.min}
        max={previewBpmRange.max}
        step={1}
        onValueChange={(value) => onChange(typeof value === 'number' ? value : value[0])}
      />
      <Input
        className="h-8 w-20 shrink-0 text-right tabular-nums"
        type="number"
        inputMode="numeric"
        aria-label={t('don.bpm')}
        min={previewBpmRange.min}
        max={previewBpmRange.max}
        step={1}
        value={shown}
        aria-invalid={typing && previewBpm(text) === null}
        onFocus={() => {
          setText(String(bpm))
          setTyping(true)
        }}
        onChange={(e) => {
          setText(e.target.value)
          const next = previewBpm(e.target.value)
          if (next !== null) onChange(next)
        }}
        onBlur={() => setTyping(false)}
      />
    </div>
  )
}

// The dressing room's tabs: what the Don wears, its puchichara, its makeup, what it stands in.
type DressTab = 'outfit' | 'puchi' | 'paint' | 'background'

/** The same look, for comparing a draft with what is saved. */
export function sameLook(a: DonLook, b: DonLook): boolean {
  return JSON.stringify(normalize(a)) === JSON.stringify(normalize(b))
}

// Required: a field added to DonLook must be compared here too.
function normalize(l: DonLook): Required<DonLook> {
  return {
    costume: l.costume,
    cos: l.cos,
    head: l.head,
    body: l.body,
    puchi: l.puchi,
    paint: l.paint ?? 0,
    background: l.background ?? 0,
    colors: l.colors ? (l.colors.map((c) => c.toUpperCase()) as DonLook['colors']) : null,
  }
}

/** An item's name in the reader's language (the shared donItemName). */
export const itemName = donItemName

export function DonTab({ id, mine }: { id: string; mine: boolean }) {
  const catalog = useQuery(donCatalogQuery)
  const don = useQuery(playerQueries.don(id, mine))
  const error = catalog.error ?? don.error
  if (!catalog.data || !don.data) {
    if (error) return <Notice>{error.message}</Notice>
    return <Skeleton className="h-[480px] w-full rounded-3xl" />
  }
  // The room starts from what the server said of this player, and is theirs from then on.
  return (
    <DonRoom
      key={`${id}/${mine}`}
      id={id}
      mine={mine}
      catalog={catalog.data}
      look={don.data.look}
    />
  )
}

function DonRoom({
  id,
  mine,
  catalog,
  look,
}: {
  id: string
  mine: boolean
  catalog: Catalog
  look: DonLook
}) {
  const { t, i18n } = useTranslation()
  const session = useSession()
  const language = i18n.resolvedLanguage ?? 'zh-Hans'
  const [saved, setSaved] = useState(look)
  const [draft, setDraft] = useState(look)
  const [motion, setMotion] = useState<(typeof motions)[number]>('Normal')
  const [bpm, setBpm] = useState<number>(donRestBpm)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [done, setDone] = useState(false)
  const [dressTab, setDressTab] = useState<DressTab>('outfit')
  // Parts that must be earned (players/don-items): locked ones the player does not own are shown
  // locked, with how to earn them.
  const donItems = useDonItems(mine)
  const barred = (kind: DonPartKind) => (itemId: number) => donItems?.barred(kind, itemId) ?? false
  const howTo = (kind: DonPartKind) => (itemId: number) =>
    (donItems?.rulesFor(kind, itemId) ?? []).map((rule) => ruleText(rule, t, language)).join(' / ')

  const dirty = !sameLook(saved, draft)
  const change = (next: Partial<DonLook>) => {
    setDone(false)
    setDraft((d) => ({ ...d, ...next }))
  }
  const save = async () => {
    setSaving(true)
    setError('')
    try {
      const answer = await api<DonAnswer>(
        endpoints.myDon,
        jsonRequest('PUT', draft, session.csrfToken),
      )
      queryClient.setQueryData(playerQueries.don(id, mine).queryKey, answer)
      setSaved(answer.look)
      setDraft(answer.look)
      setDone(true)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setSaving(false)
    }
  }

  const colors = draft.colors ?? catalog.defaultColors.p1
  // a catalog from before makeup has none to offer
  const hasPaint = (catalog.items.paint?.length ?? 0) > 0
  const hasBackground = (catalog.items.background?.length ?? 0) > 0

  return (
    <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,400px)_minmax(0,1fr)]">
      <Card className="rounded-3xl lg:sticky lg:top-20">
        <CardContent className="space-y-4">
          <div className="relative aspect-[480/560] w-full overflow-hidden rounded-2xl bg-gradient-to-b from-muted/30 to-muted/70">
            <DonPreview
              catalog={catalog}
              root={catalog.root}
              look={draft}
              motion={motion}
              bpm={bpm}
              repeatMotion
              className="absolute inset-0"
            />
          </div>
          <div className="flex flex-wrap gap-1.5" role="group" aria-label={t('don.motion')}>
            {motions.map((m) => (
              <Button
                key={m}
                size="xs"
                variant={m === motion ? 'secondary' : 'ghost'}
                aria-pressed={m === motion}
                onClick={() => setMotion(m)}
              >
                {t(`don.motions.${m}`)}
              </Button>
            ))}
          </div>
          <BpmControl bpm={bpm} onChange={setBpm} />
          <p className="text-sm text-muted-foreground">{describe(catalog, draft, language, t)}</p>
        </CardContent>
      </Card>

      {mine ? (
        <Card className="rounded-3xl">
          <CardHeader>
            <CardTitle>{t('don.dress')}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-6">
            <Tabs
              value={
                (dressTab === 'paint' && !hasPaint) || (dressTab === 'background' && !hasBackground)
                  ? 'outfit'
                  : dressTab
              }
              onValueChange={(value) => setDressTab(value as DressTab)}
              className="gap-4"
            >
              <TabsList variant="line" aria-label={t('don.dress')}>
                <TabsTrigger value="outfit">{t('don.tabs.outfit')}</TabsTrigger>
                <TabsTrigger value="puchi">{t('don.kinds.puchi')}</TabsTrigger>
                {hasPaint && <TabsTrigger value="paint">{t('don.kinds.paint')}</TabsTrigger>}
                {hasBackground && (
                  <TabsTrigger value="background">{t('don.kinds.background')}</TabsTrigger>
                )}
              </TabsList>

              <TabsContent value="outfit" className="space-y-6">
                <div
                  className="inline-flex rounded-full border p-1"
                  role="radiogroup"
                  aria-label={t('don.wear')}
                >
                  {[true, false].map((costume) => (
                    <button
                      key={String(costume)}
                      type="button"
                      role="radio"
                      aria-checked={draft.costume === costume}
                      onClick={() => change({ costume })}
                      className={cn(
                        'rounded-full px-4 py-1.5 text-sm font-medium transition-colors',
                        draft.costume === costume
                          ? 'bg-primary text-primary-foreground'
                          : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      {t(costume ? 'don.costume' : 'don.parts')}
                    </button>
                  ))}
                </div>
                {draft.costume ? (
                  <IconGrid
                    title={t('don.kinds.cos')}
                    kind="cos"
                    barred={barred('cos')}
                    howTo={howTo('cos')}
                    catalog={catalog}
                    value={draft.cos}
                    language={language}
                    onPick={(cos) => change({ cos })}
                  />
                ) : (
                  <>
                    <IconGrid
                      title={t('don.kinds.head')}
                      kind="head"
                      barred={barred('head')}
                      howTo={howTo('head')}
                      catalog={catalog}
                      value={draft.head}
                      language={language}
                      onPick={(head) => change({ head })}
                    />
                    <IconGrid
                      title={t('don.kinds.body')}
                      kind="body"
                      barred={barred('body')}
                      howTo={howTo('body')}
                      catalog={catalog}
                      value={draft.body}
                      language={language}
                      onPick={(body) => change({ body })}
                    />
                  </>
                )}
              </TabsContent>

              <TabsContent value="puchi">
                <IconGrid
                  title={t('don.kinds.puchi')}
                  hideTitle
                  kind="puchi"
                  barred={barred('puchi')}
                  howTo={howTo('puchi')}
                  catalog={catalog}
                  value={draft.puchi}
                  language={language}
                  onPick={(puchi) => change({ puchi })}
                  none={t('don.noPuchi')}
                />
              </TabsContent>

              {hasPaint && (
                <TabsContent value="paint">
                  <IconGrid
                    title={t('don.kinds.paint')}
                    hideTitle
                    kind="paint"
                    barred={barred('paint')}
                    howTo={howTo('paint')}
                    catalog={catalog}
                    value={draft.paint ?? 0}
                    language={language}
                    onPick={(paint) => change({ paint })}
                    none={t('don.noPaint')}
                    faceColor={colors[1]}
                  />
                </TabsContent>
              )}

              {hasBackground && (
                <TabsContent value="background">
                  <IconGrid
                    title={t('don.kinds.background')}
                    hideTitle
                    kind="background"
                    barred={barred('background')}
                    howTo={howTo('background')}
                    catalog={catalog}
                    value={draft.background ?? 0}
                    language={language}
                    onPick={(background) => change({ background })}
                    none={t('don.noBackground')}
                  />
                </TabsContent>
              )}
            </Tabs>

            <section className="space-y-3">
              <div className="flex items-center justify-between gap-3">
                <h3 className="text-sm font-semibold">{t('don.colors')}</h3>
                <Button
                  size="xs"
                  variant="ghost"
                  disabled={draft.colors === null}
                  onClick={() => change({ colors: null })}
                >
                  <ArrowCounterClockwiseIcon data-icon="inline-start" />
                  {t('don.defaultColors')}
                </Button>
              </div>
              <div className="flex flex-wrap gap-4">
                {colorKeys.map((key, i) => (
                  <label key={key} className="flex items-center gap-2 text-sm">
                    <input
                      type="color"
                      value={colors[i].toLowerCase()}
                      onChange={(e) => {
                        const next = [...colors] as [string, string, string]
                        next[i] = e.target.value.toUpperCase()
                        change({ colors: next })
                      }}
                      className="size-9 cursor-pointer rounded-lg border bg-transparent p-0.5"
                    />
                    {t(`don.color.${key}`)}
                  </label>
                ))}
              </div>
            </section>

            {error && <Notice>{error}</Notice>}
            {done && !dirty && <Notice kind="info">{t('don.saved')}</Notice>}
            <div className="flex flex-wrap gap-2">
              <Button disabled={!dirty || saving} onClick={() => void save()}>
                {saving ? t('don.saving') : t('don.save')}
              </Button>
              <Button variant="outline" disabled={!dirty || saving} onClick={() => setDraft(saved)}>
                {t('don.undo')}
              </Button>
            </div>
          </CardContent>
        </Card>
      ) : null}
    </div>
  )
}

function describe(
  catalog: DonCatalog,
  l: DonLook,
  language: string,
  t: (key: string, options?: Record<string, unknown>) => string,
): string {
  const name = (kind: DonPartKind, id: number) =>
    itemName(catalogItem(catalog, kind, id), language, id)
  let wears = l.costume
    ? name('cos', l.cos)
    : t('don.headAndBody', { head: name('head', l.head), body: name('body', l.body) })
  if (l.puchi > 0) wears = t('don.withPuchi', { wears, puchi: name('puchi', l.puchi) })
  const paint = l.paint ?? 0
  if (paint > 0) wears = t('don.withPaint', { wears, paint: name('paint', paint) })
  const background = l.background ?? 0
  return background > 0
    ? t('don.withBackground', { wears, background: name('background', background) })
    : wears
}

function IconGrid({
  title,
  hideTitle = false,
  kind,
  catalog,
  value,
  language,
  onPick,
  none,
  faceColor,
  barred,
  howTo,
}: {
  title: string
  // the tab already names it: the heading is only for screen readers
  hideTitle?: boolean
  kind: DonPartKind
  catalog: Catalog
  value: number
  language: string
  onPick: (id: number) => void
  none?: string
  // makeup: its sheet's first face is shown on the Don's face colour
  faceColor?: string
  // A part that must be earned and is not: shown locked, not picked; howTo says how to earn it.
  barred?: (id: number) => boolean
  howTo?: (id: number) => string
}) {
  const { t } = useTranslation()
  const items = catalog.items[kind] ?? []
  const tile = (selected: boolean) =>
    cn(
      'relative flex aspect-square items-center justify-center overflow-hidden rounded-xl border bg-card transition',
      'hover:border-primary/60 focus-visible:outline-2 focus-visible:outline-primary',
      selected && 'border-primary ring-2 ring-primary/40',
    )
  return (
    <section className="space-y-3">
      <h3 className={hideTitle ? 'sr-only' : 'text-sm font-semibold'}>{title}</h3>
      <div
        className="grid max-h-72 grid-cols-[repeat(auto-fill,minmax(4rem,1fr))] gap-2 overflow-y-auto pr-1"
        role="radiogroup"
        aria-label={title}
      >
        {none !== undefined && (
          <button
            type="button"
            role="radio"
            aria-checked={value === 0}
            title={none}
            className={cn(tile(value === 0), 'text-xs text-muted-foreground')}
            onClick={() => onPick(0)}
          >
            {none}
          </button>
        )}
        {items.map((item) => {
          const name = itemName(item, language, item.id)
          const locked = (barred?.(item.id) ?? false) && value !== item.id
          const how = locked ? howTo?.(item.id) : ''
          const label = locked ? `${name}（${t('don.locked')}${how ? `：${how}` : ''}）` : name
          return (
            <button
              key={item.id}
              type="button"
              role="radio"
              aria-checked={value === item.id}
              aria-disabled={locked}
              aria-label={label}
              title={label}
              className={cn(
                tile(value === item.id),
                locked && 'cursor-not-allowed opacity-45 grayscale',
              )}
              onClick={() => !locked && onPick(item.id)}
              style={kind === 'paint' ? { backgroundColor: faceColor } : undefined}
            >
              {(kind === 'puchi' || kind === 'paint') && !item.icon ? (
                // The first of its frames (stacked top to bottom: a puchichara has two, a
                // makeup sheet one per face).
                <img
                  {...donImage(donSource(catalog.root, item.file))}
                  alt=""
                  loading="lazy"
                  className="absolute inset-x-0 top-0 w-full"
                />
              ) : item.icon ? (
                <img
                  {...donImage(donSource(catalog.root, item.icon))}
                  alt=""
                  loading="lazy"
                  className="size-full object-contain p-1"
                />
              ) : (
                <span className="text-xs text-muted-foreground">#{item.id}</span>
              )}
              {locked && (
                <LockSimpleIcon
                  aria-hidden="true"
                  weight="fill"
                  className="absolute right-1 bottom-1 size-4 rounded-full bg-background p-0.5 text-foreground"
                />
              )}
            </button>
          )
        })}
      </div>
    </section>
  )
}
