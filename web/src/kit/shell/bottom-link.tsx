import { useEffect, useState, type ComponentType, type MouseEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleNotchIcon, SignInIcon } from '@phosphor-icons/react'
import { cn } from '../lib/utils'

type Activation = Pick<
  MouseEvent,
  'button' | 'defaultPrevented' | 'metaKey' | 'ctrlKey' | 'shiftKey' | 'altKey'
>

export function startsSignIn(event: Activation) {
  return (
    !event.defaultPrevented &&
    event.button === 0 &&
    !event.metaKey &&
    !event.ctrlKey &&
    !event.shiftKey &&
    !event.altKey
  )
}

export function BottomLink({
  href,
  icon: Icon,
  label,
  current,
  busy,
  onClick,
}: {
  href: string
  icon: ComponentType<{ className?: string; 'aria-hidden'?: boolean | 'true' | 'false' }>
  label: string
  current?: boolean
  busy?: boolean
  onClick?: (event: MouseEvent<HTMLAnchorElement>) => void
}) {
  return (
    <a
      href={href}
      onClick={onClick}
      aria-current={current ? 'page' : undefined}
      aria-busy={busy || undefined}
      className={cn(
        'flex flex-col flex-1 justify-center items-center gap-0.5 rounded-2xl outline-none min-w-0 min-h-14 font-semibold text-[0.6875rem] text-muted-foreground focus-visible:ring-3 focus-visible:ring-ring/40',
        (current || busy) && 'text-secondary-foreground',
      )}
    >
      <span
        className={cn(
          'flex justify-center items-center rounded-full w-14 h-8 transition-colors duration-200 ease-emphasized',
          current && 'bg-secondary',
          busy && 'bg-primary text-primary-foreground',
        )}
      >
        {busy ? (
          <CircleNotchIcon className="size-5 motion-safe:animate-spin" aria-hidden="true" />
        ) : (
          <Icon className="size-5" aria-hidden="true" />
        )}
      </span>
      <span
        className={cn('max-w-full truncate', !busy && 'px-1')}
        aria-live={busy === undefined ? undefined : 'polite'}
      >
        {label}
      </span>
    </a>
  )
}

/** The account centre is a full navigation. Keep the link native, including open in a new tab. */
export function SignInTab({ href }: { href: string }) {
  const { t } = useTranslation()
  const [pending, setPending] = useState(false)
  useEffect(() => {
    if (!pending) return
    const reset = () => setPending(false)
    const navigation =
      'navigation' in window && window.navigation instanceof EventTarget ? window.navigation : null
    window.addEventListener('pageshow', reset)
    navigation?.addEventListener('navigateerror', reset)
    // A stopped navigation need not emit an error. Always let the visitor retry.
    const timer = window.setTimeout(reset, 15_000)
    return () => {
      window.removeEventListener('pageshow', reset)
      navigation?.removeEventListener('navigateerror', reset)
      window.clearTimeout(timer)
    }
  }, [pending])

  return (
    <BottomLink
      href={href}
      icon={SignInIcon}
      label={t(pending ? 'shell.openingSignIn' : 'shell.signIn')}
      busy={pending}
      onClick={(event) => {
        if (!startsSignIn(event)) return
        if (pending) event.preventDefault()
        else setPending(true)
      }}
    />
  )
}
