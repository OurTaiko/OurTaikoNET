import { flushSync } from 'react-dom'

/**
 * Makes a change that moves or takes away the control that was used, and puts the focus on the
 * first of `next` that can have it: without it who uses the keyboard would start over from the top.
 */
export function keepingFocus(
  change: () => void,
  next: () => (HTMLElement | null | undefined)[],
  options?: FocusOptions,
) {
  flushSync(change)
  next()
    .find((element) => element && !element.matches(':disabled'))
    ?.focus(options)
}
