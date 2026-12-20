import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { defaultConstants } from './chart-difficulty'
import { dimensions, strongest, type Dimension } from './discovery-filters'
import { cn } from './lib/utils'
import { blockName } from './courses'
import type { Difficulty, DifficultyConstants as Constants } from './api/types'

// The difficulty constants (定数) of the chosen block: its main constant, the 75 and 99
// sub-constants and the five dimensions as a radar, all on the server's 0–15.5 scale. A
// branching block shows its master route first and can switch to the others.

const maxValue = 15.5

/** A constant as it is written: one decimal place. */
const decimal = new Intl.NumberFormat('en', {
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
  useGrouping: false,
})
export const formatConstant = (value: number) => decimal.format(value)
const format = formatConstant

export function DifficultyConstants({
  difficulty,
  className,
}: {
  difficulty: Difficulty | undefined
  className?: string
}) {
  const { t } = useTranslation()
  const heading = useId()
  const routes = difficulty?.constants ?? []
  const [chosen, setChosen] = useState<Constants['route']>()
  const shown = routes.find((r) => r.route === chosen) ?? defaultConstants(difficulty)
  const focus = shown ? strongest(shown) : []
  const routeNames: Record<string, string> = {
    normal: t('constants.normal'),
    expert: t('constants.expert'),
    master: t('constants.master'),
  }
  return (
    <section
      aria-labelledby={heading}
      className={cn(
        '@container flex min-w-0 flex-col gap-3 rounded-[24px] bg-card p-4 shadow-elev-1 sm:p-5',
        className,
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id={heading} className="text-lg font-extrabold">
          {t('constants.title')}
        </h2>
        {difficulty && (
          <span className="text-sm font-bold text-primary">
            {blockName(difficulty)} ★{difficulty.level}
          </span>
        )}
      </div>
      {!shown ? (
        <p className="text-sm text-muted-foreground">{t('constants.unavailable')}</p>
      ) : (
        <>
          {routes.length > 1 && (
            <div
              role="radiogroup"
              aria-label={t('messages.selectBranch')}
              className="grid auto-cols-fr grid-flow-col overflow-hidden rounded-[14px] border border-border bg-card"
            >
              {routes.map((r) => (
                <label
                  key={r.route}
                  className="relative grid min-h-10 place-items-center px-1 text-sm font-bold text-muted-foreground transition-colors not-first:border-l hover:bg-muted/50 has-checked:bg-muted has-checked:text-foreground has-focus-visible:ring-2 has-focus-visible:ring-ring has-focus-visible:ring-inset"
                >
                  <input
                    type="radio"
                    name={heading}
                    value={r.route}
                    checked={r.route === shown.route}
                    onChange={() => setChosen(r.route)}
                    className="absolute inset-0 size-full cursor-pointer opacity-0"
                  />
                  {routeNames[r.route] ?? r.route}
                </label>
              ))}
            </div>
          )}
          <div className="grid flex-1 items-center gap-3 @min-[24rem]:grid-cols-[minmax(9rem,2fr)_minmax(0,3fr)]">
            <ConstantValues values={shown} focus={focus} />
            <Radar values={shown} className="mx-auto w-full max-w-[17rem]" />
          </div>
          <p className="text-xs leading-relaxed text-muted-foreground">
            {t('constants.about', { max: format(maxValue) })}
          </p>
        </>
      )}
    </section>
  )
}

function ConstantValues({ values, focus }: { values: Constants; focus: Dimension[] }) {
  const { t } = useTranslation()
  return (
    <dl className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 rounded-[16px] bg-surface-low p-3 text-sm tabular-nums @min-[24rem]:grid-cols-1 @min-[33rem]:gap-4 @min-[33rem]:p-4">
      <div>
        <dt className="text-xs font-semibold text-muted-foreground">{t('constants.main')}</dt>
        <dd className="mt-1 text-4xl leading-none font-extrabold text-primary @min-[24rem]:text-5xl">
          {format(values.mainConstant)}
        </dd>
      </div>
      <div>
        <dt className="text-xs font-semibold text-muted-foreground">{t('constants.sub')}</dt>
        <dd className="mt-1 flex flex-wrap gap-x-4 gap-y-1 font-bold">
          <span>
            <span className="mr-1 text-xs font-normal text-muted-foreground">75</span>
            {format(values.subConstant75)}
          </span>
          <span>
            <span className="mr-1 text-xs font-normal text-muted-foreground">99</span>
            {format(values.subConstant99)}
          </span>
        </dd>
      </div>
      {focus.length > 0 && (
        <div className="col-span-full flex flex-wrap items-baseline gap-x-2 gap-y-1 border-t pt-2">
          <dt className="text-xs text-muted-foreground">{t('discovery.focus')}</dt>
          <dd className="wrap-anywhere">
            <strong>{focus.map((d) => t(`constants.${d}`)).join(' · ')}</strong>
          </dd>
        </div>
      )}
    </dl>
  )
}

// A pentagon per quarter of the scale, the five axes from the top clockwise, and the block's
// values as the filled shape; each axis is labelled with its name and value.
function Radar({ values, className }: { values: Constants; className?: string }) {
  const { t } = useTranslation()
  const width = 312,
    height = 242,
    cx = width / 2,
    cy = 128,
    radius = 82
  const point = (index: number, fraction: number) => {
    const angle = -Math.PI / 2 + (index * 2 * Math.PI) / dimensions.length
    return [
      cx + Math.cos(angle) * radius * fraction,
      cy + Math.sin(angle) * radius * fraction,
    ] as const
  }
  const polygon = (fractions: number[]) =>
    fractions
      .map((f, i) =>
        point(i, f)
          .map((n) => n.toFixed(1))
          .join(','),
      )
      .join(' ')
  const fraction = (d: Dimension) => Math.min(Math.max(values[d] / maxValue, 0), 1)
  const names: Record<Dimension, string> = {
    stamina: t('constants.stamina'),
    handspeed: t('constants.handspeed'),
    burst: t('constants.burst'),
    complex: t('constants.complex'),
    rhythm: t('constants.rhythm'),
  }
  return (
    <figure className={className}>
      <svg
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={dimensions.map((d) => `${names[d]} ${format(values[d])}`).join(', ')}
        className="h-auto w-full overflow-visible"
      >
        {[0.25, 0.5, 0.75, 1].map((ring) => (
          <polygon
            key={ring}
            points={polygon(dimensions.map(() => ring))}
            className={cn('fill-none stroke-border', ring === 1 ? 'stroke-[2]' : 'stroke-[1.5]')}
          />
        ))}
        {dimensions.map((d, i) => {
          const [x, y] = point(i, 1)
          return (
            <line key={d} x1={cx} y1={cy} x2={x} y2={y} className="stroke-border stroke-[1.5]" />
          )
        })}
        <polygon
          points={polygon(dimensions.map(fraction))}
          className="fill-primary/25 stroke-primary stroke-[2.5] [stroke-linejoin:round]"
        />
        {/* Vertex dots, except near the centre where they would only pile up. */}
        {dimensions.map((d, i) => {
          if (fraction(d) < 0.03) return null
          const [x, y] = point(i, fraction(d))
          return (
            <circle key={d} cx={x} cy={y} r={4} className="fill-card stroke-outline stroke-[2]" />
          )
        })}
        {dimensions.map((d, i) => {
          const [x, y] = point(i, 1.18)
          const anchor = Math.abs(x - cx) < 4 ? 'middle' : x > cx ? 'start' : 'end'
          const top = i === 0
          return (
            <text
              key={d}
              x={x}
              y={top ? y - 14 : y - 4}
              textAnchor={anchor}
              className="fill-foreground"
            >
              <tspan x={x} className="fill-muted-foreground text-[14px] font-semibold">
                {names[d]}
              </tspan>
              <tspan x={x} dy={18} className="text-[16px] font-extrabold tabular-nums">
                {format(values[d])}
              </tspan>
            </text>
          )
        })}
      </svg>
    </figure>
  )
}
