import type { ReactNode } from 'react'
import { ArrowCounterClockwiseIcon } from '@phosphor-icons/react'
import { useTranslation } from 'react-i18next'
import { isMissing } from '../api/missing'
import { Button } from './ui/button'

// What a page shows in place of the thing it is about when there is none: a heading, a line of
// why, and the ways on its caller gives.
export function PageProblem({ title, children }: { title: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-4 rounded-[20px] border border-dashed bg-card/60 px-6 py-16 text-center [&>p]:max-w-lg [&>p]:text-muted-foreground">
      <h1 className="text-2xl font-extrabold sm:text-3xl">{title}</h1>
      {children}
    </div>
  )
}

// A page whose own read failed. A thing that is not there is said so in the page's words
// (`missing`); any other failure shows what the API said and offers to read again. `children`
// are the ways on (a link back to the list).
export function ReadProblem({
  error,
  missing,
  onRetry,
  children,
}: {
  error: Error
  missing: string
  onRetry: () => void
  children?: ReactNode
}) {
  const { t } = useTranslation()
  const gone = isMissing(error)
  return (
    <PageProblem title={gone ? missing : t('messages.readFailed')}>
      <p role="alert">{gone ? t('messages.notFoundText') : error.message}</p>
      {!gone && (
        <Button variant="outline" size="default" onClick={onRetry}>
          <ArrowCounterClockwiseIcon aria-hidden="true" />
          {t('messages.reload')}
        </Button>
      )}
      {children}
    </PageProblem>
  )
}
