import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { RemoteFile } from 'otview'
import type { Hands, HandsView } from 'otview/hands'
import { Notice } from '@players/notice'
import { playerAssets } from '@sitekit/chart-player-assets'
import { Button } from '@sitekit/components/ui/button'

const views = ['shoulder', 'side', 'cabinet', 'player'] as const satisfies readonly HandsView[]

// What the person plays here, over and over: dons and kas by turns, then a roll of each.
const bar = 4
const bars = 60
const demo = Array.from({ length: bars }, (_, n) =>
  [
    [0, 2],
    [0.5, 1],
    [1, 3],
    [1.5, 0],
    ...Array.from({ length: 8 }, (_, i) => [2 + i / 8, i % 2 ? 1 : 2]),
    [3.25, 3],
    [3.25, 0],
  ].map(([time, key]) => ({ time: n * bar + time, key })),
).flat()

/**
 * A person at the drum as a recorded play shows them, to look at: `person` is a model of a
 * player's, on the site or still a file of the visitor's; null, the one who comes with the player.
 */
export function ModelStage({ person }: { person: RemoteFile | Blob | null }) {
  const { t } = useTranslation()
  const box = useRef<HTMLDivElement>(null)
  const [hands, setHands] = useState<Hands | null>(null)
  const [view, setView] = useState<HandsView>('shoulder')
  const [error, setError] = useState('')
  useEffect(() => {
    const parent = box.current
    if (!parent) return
    let gone = false
    let made: Hands | null = null
    let frame = 0
    // A model that cannot be used is said to be so, not stood in for.
    let failed = false
    const watch = new ResizeObserver(() => {
      const scale = Math.min(devicePixelRatio, 2)
      made?.resize(
        Math.max(1, Math.round(parent.clientWidth * scale)),
        Math.max(1, Math.round(parent.clientHeight * scale)),
      )
    })
    setError('')
    setHands(null)
    void (async () => {
      const [{ createHands }, own] = await Promise.all([
        import('otview/hands'),
        // A file of the visitor's is lent to the player under an address of its own.
        person instanceof Blob ? { urls: [URL.createObjectURL(person)] } : person,
      ])
      try {
        const created = await createHands({
          assets: playerAssets(),
          person: own,
          onPersonFailed: () => {
            failed = true
          },
        })
        if (gone || failed) {
          created.dispose()
          if (!gone) setError(t('models.unusable'))
          return
        }
        made = created
      } finally {
        if (person instanceof Blob) own?.urls.forEach((url) => URL.revokeObjectURL(url))
      }
      made.canvas.style.cssText = 'position:absolute;inset:0;width:100%;height:100%'
      parent.append(made.canvas)
      made.play(demo)
      watch.observe(parent)
      setHands(made)
      const begun = performance.now()
      const draw = (now: number) => {
        made?.draw(((now - begun) / 1000) % (bars * bar), null)
        frame = requestAnimationFrame(draw)
      }
      frame = requestAnimationFrame(draw)
    })().catch((reason: unknown) => {
      if (!gone) setError(reason instanceof Error ? reason.message : String(reason))
    })
    return () => {
      gone = true
      cancelAnimationFrame(frame)
      watch.disconnect()
      made?.canvas.remove()
      made?.dispose()
    }
  }, [person, t])
  useEffect(() => hands?.setView(view, false), [hands, view])
  return (
    <div className="space-y-2">
      {error && <Notice>{error}</Notice>}
      <div
        ref={box}
        className="relative aspect-video w-full overflow-hidden rounded-xl bg-[#28242e]"
        data-testid="model-stage"
        data-ready={!!hands}
      >
        {!hands && !error && (
          <p role="status" className="absolute inset-0 grid place-content-center text-white/70">
            {t('models.loading')}
          </p>
        )}
      </div>
      <div className="flex flex-wrap gap-1.5" role="group" aria-label={t('models.view.label')}>
        {views.map((name) => (
          <Button
            key={name}
            size="sm"
            variant={name === view ? 'secondary' : 'ghost'}
            aria-pressed={name === view}
            onClick={() => setView(name)}
          >
            {t(`models.view.${name}`)}
          </Button>
        ))}
      </div>
    </div>
  )
}
