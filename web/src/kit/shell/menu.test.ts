import { describe, expect, it } from 'vitest'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zh from '../locales/zh-Hans.json'
import { i18n } from '../i18n'
import { findPages, pageNamed } from '../search/pages'
import { areaOf } from '../source'
import { searchPages, siteMenu } from './menu'
import type { SiteRoles } from './site'

const nobody: SiteRoles = { siteAdmin: false, titleManager: false, groups: [] }
const everything: SiteRoles = {
  siteAdmin: true,
  titleManager: true,
  groups: ['FANMADE_MANAGER', 'OFFICIAL_MANAGER'],
}
const t = i18n.getFixedT('zh-Hans')
const menu = (roles = nobody, user: { id: string } | null = null) =>
  siteMenu({ t, user, roles, source: 'official', canUpload: !!user })
const pages = (roles = nobody, user: { id: string } | null = null) =>
  searchPages(menu(roles, user), t)
const found = (query: string, among = pages(everything, { id: 'u1' })) =>
  findPages(among, query).map(({ page }) => page.href)

// An address the site does not know is taken for an old one of a source, and turned to there.
it('leads only to addresses the site knows', () => {
  const { home, sections } = menu(everything, { id: 'u1' })
  const items = [home, ...sections.flatMap((section) => section.items)]
  expect(items.map((item) => item.href)).toContain('/manage/visits')
  expect(items.filter((item) => !item.external && areaOf(item.href) === null)).toEqual([])
})

describe('the pages a search finds', () => {
  it('are those the visitor may open', () => {
    expect(found('游戏设置', pages())).toEqual([])
    expect(found('管理', pages())).toEqual([])
    expect(found('管理', pages(nobody, { id: 'u1' }))).toEqual([])
    expect(found('游戏设置')).toEqual(['/me/game-settings'])
    expect(found('访问统计')).toEqual(['/manage/visits'])
    // Not one that is being tried out.
    expect(found('人物模型')).toEqual([])
  })

  it('are of the source the menu is turned to', () => {
    expect(pages().find((page) => page.key === 'playlists')).toMatchObject({
      href: '/official/playlists',
      source: 'official',
      section: '歌曲',
    })
  })

  it('come by name, the very name first, then by alias', () => {
    expect(found('称号')).toEqual([
      '/titles',
      '/me/titles',
      '/manage/titles',
      // 发放称号
      '/manage/rewards',
    ])
    expect(found('改名牌')).toEqual(['/me/titles'])
    expect(findPages(pages(), '编辑器')).toMatchObject([
      { page: { key: 'editor' }, alias: '谱面编辑器' },
    ])
    expect(found('谱面编辑器')).toEqual(['/edit'])
    expect(found('')).toEqual([])
  })

  it('are named by the whole of their name only, not by an alias', () => {
    const all = pages(everything, { id: 'u1' })
    expect(pageNamed(all, ' 游戏 设置 ')?.key).toBe('gameSettings')
    expect(pageNamed(all, 'ourtaikoedit')?.key).toBe('editor')
    expect(pageNamed(all, '设置')).toBeUndefined()
    expect(pageNamed(all, '改名牌')).toBeUndefined()
    expect(pageNamed(all, '')).toBeUndefined()
  })
})

it('has other words for pages of the menu alone, for the same ones in every language', () => {
  const { home, sections } = menu(everything, { id: 'u1' })
  const keys = [home, ...sections.flatMap((section) => section.items)]
    .filter((item) => !item.hidden)
    .map((item) => item.key)
    .sort()
  for (const words of [zh, en, ja, ko])
    expect(Object.keys(words.shell.pageAliases).sort()).toEqual(keys)
})
