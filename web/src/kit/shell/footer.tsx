// The card at the foot of every page, part of the frame (./shell) rather than of any area, so
// that it is the same everywhere and moves aside with the menu like the page does. After
// Moesekai's footer, kept low: where to find the site's people and send feedback, how busy the site
// is, and the small print. The site's pages are the menu's to list.
import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BugIcon,
  CloudArrowDownIcon,
  EyeIcon,
  GithubLogoIcon,
  UsersIcon,
  type Icon,
} from '@phosphor-icons/react'
import { cn } from '../lib/utils'
import {
  BilibiliMark,
  DiscordMark,
  QQMark,
  bilibiliAddress,
  discordAddress,
  qqGroupAddress,
  sourceCodeAddress,
} from './community'
import { useVisitSummary } from './visits'
import { presenceQueries } from '../queries/presence'
import { refreshSource, useDistributionSource } from '../distribution'

const licenseAddress = 'https://www.gnu.org/licenses/agpl-3.0.html'
// The country database that routes mainland visitors' 3D Don files (CC BY 4.0, which asks for
// this credit in DB-IP's own words).
const dbipAddress = 'https://db-ip.com'

const badgeClass =
  'inline-flex items-center gap-2 border border-border hover:bg-accent px-3 rounded-[12px] outline-none h-9 font-semibold text-sm transition-colors focus-visible:ring-3 focus-visible:ring-ring/40'
const smallLinkClass =
  'rounded-sm outline-none hover:text-primary focus-visible:ring-3 focus-visible:ring-ring/40'

function Away({
  href,
  className,
  children,
}: {
  href: string
  className?: string
  children: ReactNode
}) {
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className={className}>
      {children}
    </a>
  )
}

/** One line of what is known of the site now, its icon in front. */
function Fact({
  icon: Mark,
  children,
  ...props
}: {
  icon: Icon
  children: ReactNode
  'data-testid': string
}) {
  return (
    <p className="flex items-center gap-1.5" {...props}>
      <Mark className="size-4 shrink-0" aria-hidden="true" />
      {children}
    </p>
  )
}

export function FrameFooter() {
  const { t, i18n } = useTranslation()
  // How much the site is visited; the line is left out until that is known.
  const visits = useVisitSummary()
  // How many players are at the game or the website now; left out until that is known.
  const online = useQuery(presenceQueries.summary).data
  // Where this visitor's public files (avatars, art, the web player) come from.
  const files = useDistributionSource()
  const number = new Intl.NumberFormat(i18n.language)
  return (
    <footer
      data-testid="site-footer"
      className="space-y-4 bg-card shadow-elev-1 px-5 sm:px-6 py-5 rounded-[28px] text-foreground"
    >
      <div className="flex flex-wrap justify-between items-center gap-x-8 gap-y-3">
        {/* On a phone the top bar's name is enough. */}
        <div className="hidden sm:block flex-1 basis-64">
          <a
            href="/"
            className="inline-block rounded-full outline-none font-extrabold text-primary text-xl tracking-tight focus-visible:ring-3 focus-visible:ring-ring/40"
          >
            OurTaikoNET
          </a>
          <p className="text-muted-foreground text-xs">{t('shell.footer.tagline')}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Away href={bilibiliAddress} className={cn(badgeClass, 'text-[#fb7299]')}>
            <BilibiliMark className="size-[18px]" />
            Bilibili
          </Away>
          <Away href={sourceCodeAddress} className={cn(badgeClass, 'text-muted-foreground')}>
            <GithubLogoIcon className="size-[18px]" weight="fill" aria-hidden="true" />
            GitHub
          </Away>
          <Away href={qqGroupAddress} className={cn(badgeClass, 'text-[#0099ff]')}>
            <QQMark className="size-[18px]" />
            {t('shell.footer.qqGroup')}
          </Away>
          <Away href={discordAddress} className={cn(badgeClass, 'text-[#5865f2]')}>
            <DiscordMark className="size-[18px]" />
            Discord
          </Away>
          <Away
            href={`${sourceCodeAddress}/issues`}
            className={cn(badgeClass, 'text-muted-foreground')}
          >
            <BugIcon className="size-[18px]" aria-hidden="true" />
            {t('shell.footer.feedback')}
          </Away>
        </div>
      </div>

      <div className="space-y-2 pt-4 border-t border-border text-muted-foreground text-xs">
        <div className="flex flex-wrap gap-x-5 gap-y-1">
          {visits && (
            <Fact icon={EyeIcon} data-testid="site-visits">
              <span>
                {t('shell.footer.visits', {
                  total: number.format(visits.total.views),
                  today: number.format(visits.today.views),
                  visitors: number.format(visits.today.visitors),
                })}
              </span>
            </Fact>
          )}
          {online && (
            <Fact icon={UsersIcon} data-testid="site-online">
              <span>
                {t('shell.footer.online', {
                  count: online.online,
                  game: number.format(online.game),
                  web: number.format(online.web),
                })}
              </span>
            </Fact>
          )}
          {files && (
            <Fact icon={CloudArrowDownIcon} data-testid="site-file-source">
              <span>
                {t('shell.footer.source', {
                  name: t(
                    files.mirror ? 'shell.footer.sourceMirror' : 'shell.footer.sourceCanonical',
                  ),
                  host: new URL(files.baseUrl).host,
                })}{' '}
                <a
                  href="#"
                  className="underline underline-offset-2 hover:text-foreground whitespace-nowrap"
                  onClick={(event) => {
                    event.preventDefault()
                    void refreshSource()
                  }}
                >
                  {t('shell.footer.sourceRefresh')}
                </a>
              </span>
            </Fact>
          )}
        </div>
        <p>
          © {new Date().getFullYear()} OurTaiko · {t('shell.footer.nonProfit')} ·{' '}
          <Away href={licenseAddress} className={smallLinkClass}>
            AGPL-3.0-or-later
          </Away>{' '}
          ·{' '}
          <Away href={dbipAddress} className={smallLinkClass}>
            IP Geolocation by DB-IP
          </Away>
        </p>
        <p>{t('shell.footer.notice')}</p>
      </div>
    </footer>
  )
}
