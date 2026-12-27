// A page with changes not saved yet asks before it is left. The browser asks by itself when the
// whole site is left or loaded anew; moving within the site loads nothing, so the root
// (src/root.tsx) passes every way of doing that through here: links, visit() and the back and
// forward buttons.
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { useNotification } from './notification-context'

/** Whether the page may be left: the person's answer. */
type Ask = () => Promise<boolean>
let held: { ask: Ask; address: string; state: unknown } | null = null

/** Holds the page being shown until what is returned is called: `ask` is asked before it is left. */
export function holdPage(ask: Ask) {
  const mine = {
    ask,
    address: location.pathname + location.search,
    state: history.state as unknown,
  }
  held = mine
  const warn = (event: BeforeUnloadEvent) => {
    if (held === mine) event.preventDefault()
  }
  window.addEventListener('beforeunload', warn)
  return () => {
    window.removeEventListener('beforeunload', warn)
    if (held === mine) held = null
  }
}

export const pageHeld = () => !!held

/** Goes on with `go`, which leaves the page: at once, or after a yes when the page is held. */
export function leave(go: () => void) {
  const page = held
  if (!page) return go()
  void page.ask().then((yes) => {
    if (!yes) return
    if (held === page) held = null
    go()
  })
}

/**
 * After the back or forward button: true when the page is held. The browser has already moved to
 * the other address, so the page's own is put back on top of it, and a yes goes back once more.
 */
export function heldBack() {
  if (!held || location.pathname + location.search === held.address) return false
  history.pushState(held.state, '', held.address)
  leave(() => history.back())
  return true
}

/** Asks before the page is left while it has changes that are not saved. */
export function useLeaveGuard(unsaved: boolean) {
  const { t } = useTranslation()
  const { confirm } = useNotification()
  useEffect(() => {
    if (!unsaved) return
    return holdPage(() =>
      confirm({
        title: t('messages.leaveUnsavedTitle'),
        message: t('messages.leaveUnsaved'),
        confirmLabel: t('messages.leavePage'),
        destructive: true,
      }),
    )
  }, [unsaved, confirm, t])
}
