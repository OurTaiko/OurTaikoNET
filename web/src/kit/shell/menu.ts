// The pages of the site, as its menu lists them: the one list of them, which the menu, the route in
// the top bar and the search of the whole site all read, so a page added here is in all three. Who
// may not open a page is not told of it.
import type { ComponentType } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import {
  ChartBarIcon,
  CompassIcon,
  ConfettiIcon,
  FlagIcon,
  FolderIcon,
  GameControllerIcon,
  GiftIcon,
  HouseIcon,
  ChatsCircleIcon,
  SealCheckIcon,
  HashIcon,
  IdentificationCardIcon,
  MedalIcon,
  MegaphoneIcon,
  LockSimpleIcon,
  PencilRulerIcon,
  PersonIcon,
  PlaylistIcon,
  ShieldStarIcon,
  StarIcon,
  SlidersHorizontalIcon,
  TagIcon,
  UsersThreeIcon,
  UsersIcon,
} from '@phosphor-icons/react'
import { packRoles } from '../dans/rules'
import type { SitePage } from '../search/pages'
import { managesSongs, useAccount } from '../session'
import { sourceOf, type SourceId } from '../source'
import { mayUploadTo, useRememberedSource, useSiteRoles, type SiteRoles } from './site'

export type MenuItem = {
  key: string
  href: string
  label: string
  icon: ComponentType<{ className?: string; 'aria-hidden'?: boolean | 'true' | 'false' }>
  /** Addresses that light the item besides its own. */
  also?: string[]
  /** An address under href that is another item's. */
  except?: string
  /** Lit only at exactly its address. */
  exact?: boolean
  external?: boolean
  /** Listed nowhere but on its own page for now: that is being tried out, and has only its address. */
  hidden?: boolean
}

export type GroupId = 'songs' | 'players' | 'you' | 'manage' | 'more'
export type SiteMenu = Record<GroupId, MenuItem[]> & {
  home: MenuItem
  /** The groups that have any page for this visitor, in the menu's order. */
  sections: { key: GroupId; label: string; items: MenuItem[] }[]
}

/** The menu of one visitor, its songs those of `source`. */
export function siteMenu({
  t,
  user,
  roles,
  source,
  canUpload,
}: {
  t: TFunction
  user: { id: string } | null
  roles: SiteRoles
  source: SourceId
  /** Whether they may upload to that source. */
  canUpload: boolean
}): SiteMenu {
  const songs: MenuItem[] = [
    {
      key: 'browse',
      href: `/${source}/`,
      label: t('shell.browse'),
      icon: CompassIcon,
      exact: true,
      also: [`/${source}/charts`],
    },
    {
      key: 'playlists',
      href: `/${source}/playlists`,
      label: t('shell.playlists'),
      icon: PlaylistIcon,
    },
  ]
  const players: MenuItem[] = [
    {
      key: 'players',
      href: '/players',
      label: t('shell.directory'),
      icon: UsersIcon,
      // Your own page is under You.
      except: user ? `/players/${user.id}` : undefined,
    },
    { key: 'dans', href: '/dans', label: t('shell.dans'), icon: MedalIcon },
    { key: 'titles', href: '/titles', label: t('shell.titles'), icon: TagIcon },
    { key: 'models', href: '/models', label: t('shell.models'), icon: PersonIcon, hidden: true },
    { key: 'events', href: '/events', label: t('shell.events'), icon: ConfettiIcon },
  ]
  const you: MenuItem[] = user
    ? [
        {
          key: 'me',
          href: `/players/${user.id}`,
          label: t('shell.myPage'),
          icon: IdentificationCardIcon,
        },
        { key: 'myTitles', href: '/me/titles', label: t('shell.myTitles'), icon: SealCheckIcon },
        {
          key: 'gameSettings',
          href: '/me/game-settings',
          label: t('shell.gameSettings'),
          icon: SlidersHorizontalIcon,
        },
        {
          key: 'chats',
          href: '/chats',
          label: t('shell.chats'),
          icon: ChatsCircleIcon,
        },
        // What is yours of the source the menu is turned to: your charts, then your playlists.
        ...(canUpload
          ? [
              {
                key: 'charts',
                href: `/${source}/me/charts`,
                label: t('shell.charts'),
                icon: FolderIcon,
              },
            ]
          : []),
        {
          key: 'myPlaylists',
          href: `/${source}/me/playlists`,
          label: t('shell.myPlaylists'),
          icon: PlaylistIcon,
        },
      ]
    : []
  // What only those who manage the site see, under /manage/: the title catalog for its
  // managers; players' user groups, the playlists the home page recommends, the announcements
  // and the visit count for the site's administrator.
  const manage: MenuItem[] = user
    ? [
        ...(roles.titleManager
          ? [
              {
                key: 'titleAdmin',
                href: '/manage/titles',
                label: t('shell.titleAdmin'),
                icon: ShieldStarIcon,
              },
              {
                key: 'rewardCentre',
                href: '/manage/rewards',
                label: t('shell.rewardCentre'),
                icon: GiftIcon,
              },
            ]
          : []),
        // The managers of either source, and the site's administrator, keep the 段位 packs
        // (段位包) and decide the changes asked for the fixed courses (段位审核).
        ...(packRoles(roles).manages
          ? [
              {
                key: 'danPacks',
                href: '/manage/dan-packs',
                label: t('shell.danPacks'),
                icon: MedalIcon,
              },
              {
                key: 'danAdmin',
                href: '/manage/dans',
                label: t('shell.danAdmin'),
                icon: LockSimpleIcon,
              },
            ]
          : []),
        ...(managesSongs(roles)
          ? [
              // Each source's managers: the reports of the tags on its songs, with the catalog of tags (标签管理).
              {
                key: 'tagAdmin',
                href: '/manage/tags',
                label: t('shell.tagAdmin'),
                icon: HashIcon,
              },
              // And its events, with who entered them (活动管理).
              {
                key: 'eventAdmin',
                href: '/manage/events',
                label: t('shell.eventAdmin'),
                icon: ConfettiIcon,
              },
            ]
          : []),
        ...(roles.siteAdmin
          ? [
              {
                key: 'userGroups',
                href: '/manage/groups',
                label: t('shell.manage'),
                icon: UsersThreeIcon,
              },
              {
                key: 'complaints',
                href: '/manage/players',
                label: t('shell.complaints'),
                icon: FlagIcon,
              },
              {
                key: 'featured',
                href: '/manage/featured',
                label: t('shell.featured'),
                icon: StarIcon,
              },
              {
                key: 'announcements',
                href: '/manage/announcements',
                label: t('shell.announcements'),
                icon: MegaphoneIcon,
              },
              {
                key: 'visits',
                href: '/manage/visits',
                label: t('shell.visits'),
                icon: ChartBarIcon,
              },
            ]
          : []),
      ]
    : []
  const home: MenuItem = {
    key: 'home',
    href: '/',
    label: t('shell.home'),
    icon: HouseIcon,
    exact: true,
  }
  const player: MenuItem = {
    key: 'player',
    href: 'https://play.ourtaiko.org/',
    label: t('shell.player'),
    icon: GameControllerIcon,
    external: true,
  }
  // The other OurTaiko programs: the chart editor here, the game on its own site.
  const more: MenuItem[] = [
    { key: 'editor', href: '/edit', label: t('shell.editor'), icon: PencilRulerIcon },
    player,
  ]
  const sections: SiteMenu['sections'] = [
    { key: 'songs', label: t('shell.songs'), items: songs },
    { key: 'players', label: t('shell.community'), items: players },
    { key: 'you', label: t('shell.you'), items: you },
    { key: 'manage', label: t('shell.manageGroup'), items: manage },
    { key: 'more', label: t('shell.more'), items: more },
  ]
  return {
    home,
    songs,
    players,
    you,
    manage,
    more,
    sections: sections.filter((section) => section.items.length > 0),
  }
}

/**
 * The menu's pages as the search finds them, with the other words each is known by
 * (shell.pageAliases, by the item's key). A hidden page is not found either.
 */
export function searchPages(menu: SiteMenu, t: TFunction): SitePage[] {
  const aliases = t('shell.pageAliases', { returnObjects: true }) as Record<string, string[]>
  const page = (item: MenuItem, section?: string): SitePage => ({
    key: item.key,
    href: item.href,
    label: item.label,
    icon: item.icon,
    external: item.external,
    section,
    source: item.external ? undefined : (sourceOf(item.href) ?? undefined),
    aliases: aliases[item.key] ?? [],
  })
  return [
    page(menu.home),
    ...menu.sections.flatMap(({ label, items }) =>
      items.filter((item) => !item.hidden).map((item) => page(item, label)),
    ),
  ]
}

/** The same pages for a page of no source, where the menu is turned to the source used last. */
export function useSearchPages(): SitePage[] {
  const { t } = useTranslation()
  const user = useAccount()
  const roles = useSiteRoles(user?.id)
  const source = useRememberedSource()
  return searchPages(siteMenu({ t, user, roles, source, canUpload: mayUploadTo(source, roles) }), t)
}
