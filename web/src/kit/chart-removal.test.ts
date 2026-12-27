import { expect, it } from 'vitest'
import type { ChartBase, UserBase } from './api/types'
import { asksReason, removalReady } from './chart-removal'
import en from './locales/en.json'
import ja from './locales/ja.json'
import ko from './locales/ko.json'
import zh from './locales/zh-Hans.json'
import { isRemovalReason, removalReasons } from './removal-reasons'

const chart = (ownerIds: string[]) => ({ id: 'abc', ownerId: ownerIds[0], ownerIds }) as ChartBase
const player = (id: string, isAdmin = false) => ({ id, isAdmin }) as UserBase

it("asks a manager why, and only for someone else's chart", () => {
  expect(asksReason(chart(['owner']), player('manager', true))).toBe(true)
  expect(asksReason(chart(['owner']), player('owner'))).toBe(false)
  expect(asksReason(chart(['owner', 'manager']), player('manager', true))).toBe(false)
  expect(asksReason(chart(['owner']), null)).toBe(false)
  // An official chart is the built-in account's: there is nobody to tell.
  expect(asksReason(chart(['0'.repeat(32)]), player('manager', true))).toBe(false)
})

it('waits for a choice, and for a note when the reason is another', () => {
  expect(removalReady(null, 'note')).toBe(false)
  expect(removalReady('silent', '')).toBe(true)
  expect(removalReady('official_content', '')).toBe(true)
  expect(removalReady('other', '  ')).toBe(false)
  expect(removalReady('other', 'Same as another')).toBe(true)
})

it('names every reason in every language, to the manager and to the owner', () => {
  expect(isRemovalReason('silent')).toBe(false)
  for (const locale of [en, ja, ko, zh]) {
    expect(Object.keys(locale.chartRemoval.reason).sort()).toEqual([...removalReasons].sort())
    expect(Object.keys(locale.notificationCenter.removalReason).sort()).toEqual(
      [...removalReasons].sort(),
    )
  }
})
