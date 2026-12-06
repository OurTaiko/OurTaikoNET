import type { ReactNode } from 'react'

/**
 * The top of a main page, the same on every page the menu leads to: the heading, a note beside
 * it (how many there are), what the page offers at the right, and what follows below.
 */
export function PageHero({
  title,
  id,
  note,
  actions,
  children,
}: {
  title: string
  /** Names the heading, for the section it labels. */
  id?: string
  note?: ReactNode
  actions?: ReactNode
  children?: ReactNode
}) {
  return (
    <header className="space-y-4">
      <div className="flex flex-col gap-x-6 gap-y-3 lg:flex-row lg:items-end lg:justify-between">
        <div className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1">
          <h1 id={id} className="text-4xl leading-[1.1] font-extrabold tracking-tight sm:text-5xl">
            {title}
          </h1>
          {note}
        </div>
        {actions}
      </div>
      {children}
    </header>
  )
}
