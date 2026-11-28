import { useState } from 'react'
import { invalidatePlayers } from '@players/queries'
import { useNotification } from '@sitekit/notification-context'

/**
 * Does something on the server and reads everything again, which shows most of what was done;
 * `done` says what the page does not show by itself. A failure is told over the page, or, with
 * `quiet`, only answered, for a dialog to show in itself.
 */
export function useRun() {
  const { notify } = useNotification()
  const [busy, setBusy] = useState(false)
  const run = async <T>(
    work: () => Promise<T>,
    done?: string | ((result: T) => string),
    quiet = false,
  ) => {
    setBusy(true)
    try {
      const result = await work()
      await invalidatePlayers()
      if (done) notify(typeof done === 'string' ? done : done(result), 'success')
      return ''
    } catch (e) {
      const failure = (e as Error).message
      if (!quiet) notify(failure, 'error')
      return failure
    } finally {
      setBusy(false)
    }
  }
  return { busy, run }
}
