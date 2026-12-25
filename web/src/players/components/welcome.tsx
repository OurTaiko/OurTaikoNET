// The home page's word to someone new: what the site is and where to start. Shown to visitors
// who are not signed in, until they close it; that is kept per browser.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowSquareOutIcon, XIcon } from '@phosphor-icons/react'
import { buttonVariants } from '@sitekit/components/ui/button'
import { useSession } from '@players/session'

const storageKey = 'ourtaiko-net-welcome'
const playAddress = 'https://play.ourtaiko.org/'

// Both libraries share a row on phones. Let longer translations make the row taller.
const chartLink =
  'max-sm:h-auto max-sm:min-h-10 max-sm:p-2 max-sm:whitespace-normal text-center text-balance wrap-anywhere'

function closedBefore() {
  try {
    return localStorage.getItem(storageKey) === 'closed'
  } catch {
    return false
  }
}

export function Welcome() {
  const { t } = useTranslation()
  const { user, loading } = useSession()
  const [closed, setClosed] = useState(closedBefore)
  if (loading || user || closed) return null
  const close = () => {
    setClosed(true)
    try {
      localStorage.setItem(storageKey, 'closed')
    } catch {
      // Private browsing: closed for this visit only.
    }
  }
  return (
    <section
      aria-labelledby="welcome-heading"
      data-testid="home-welcome"
      className="relative bg-card shadow-elev-1 p-5 sm:p-6 rounded-[28px]"
    >
      <h2
        id="welcome-heading"
        className="pr-10 font-extrabold text-xl tracking-tight wrap-anywhere"
      >
        {t('home.welcome.title')}
      </h2>
      <p className="mt-1 max-w-2xl text-muted-foreground text-sm">{t('shell.footer.tagline')}</p>
      <div className="grid grid-cols-2 sm:flex sm:flex-wrap gap-2 mt-4">
        <a href="/fanmade/" className={buttonVariants({ className: chartLink })}>
          {t('home.welcome.fanmade')}
        </a>
        <a
          href="/official/"
          className={buttonVariants({ variant: 'secondary', className: chartLink })}
        >
          {t('home.welcome.official')}
        </a>
        <a
          href={playAddress}
          target="_blank"
          rel="noopener noreferrer"
          className={buttonVariants({ variant: 'outline', className: 'col-span-full' })}
        >
          {t('shell.player')}
          <ArrowSquareOutIcon aria-hidden="true" className="size-4" />
        </a>
      </div>
      <button
        type="button"
        aria-label={t('home.welcome.close')}
        title={t('home.welcome.close')}
        onClick={close}
        className="top-4 right-4 absolute inline-flex justify-center items-center hover:bg-accent rounded-full outline-none size-9 text-muted-foreground transition-colors focus-visible:ring-3 focus-visible:ring-ring/40"
      >
        <XIcon aria-hidden="true" className="size-5" />
      </button>
    </section>
  )
}
