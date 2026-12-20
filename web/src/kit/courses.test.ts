import { expect, it } from 'vitest'
import { i18n } from './i18n'
import {
  blockName,
  groupBlock,
  groupCourses,
  parseTjaCourse,
  slotFromKey,
  slotKey,
} from './courses'

it('names a block from the block or its slot key', async () => {
  await i18n.changeLanguage('en')
  expect(blockName({ course: 'Oni', side: 'single' })).toBe(i18n.t('messages.oni'))
  expect(blockName({ course: 'Oni', side: 'p1' })).toBe(`${i18n.t('messages.oni')} 1P`)
  expect(blockName('Edit_2p')).toBe(`${i18n.t('messages.uraOni')} 2P`)
  expect(blockName('Tower')).toBe('Tower')
})

it('reads COURSE as both APIs do, Ura included', () => {
  expect(['0', 'easy', ' Oni ', '4', 'edit', 'URA'].map(parseTjaCourse)).toEqual([
    'Easy',
    'Easy',
    'Oni',
    'Edit',
    'Edit',
    'Edit',
  ])
  expect(parseTjaCourse('Tower')).toBeUndefined()
})

it('orders course groups from Easy to Ura', () => {
  const block = (course: string) => ({ course, side: 'single' as const, level: 1, maker: '' })
  expect(groupCourses(['Edit', 'Easy', 'Oni'].map(block)).map((g) => g.base)).toEqual([
    'Easy',
    'Oni',
    'Edit',
  ])
})

it('reads a slot key back into its course and side', () => {
  for (const side of ['single', 'p1', 'p2'] as const)
    expect(slotFromKey(slotKey({ course: 'Edit', side }))).toEqual({ course: 'Edit', side })
})

it('keeps the chosen side across courses and falls back to the first available part', () => {
  const single = { course: 'Oni', side: 'single' as const, level: 9, maker: '' }
  const p1 = { ...single, side: 'p1' as const }
  const p2 = { ...single, side: 'p2' as const }
  expect(groupBlock(groupCourses([p2, single, p1])[0], 'p2')).toBe(p2)
  expect(groupBlock(groupCourses([p2, single])[0], 'p1')).toBe(single)
  expect(groupBlock(groupCourses([p2, p1])[0], 'single')).toBe(p1)
})
