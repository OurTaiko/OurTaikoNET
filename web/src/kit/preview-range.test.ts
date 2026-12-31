import { expect, test } from 'vitest'
import { maxPreview, validPreviewRange } from './preview-range'

test('a preview may stand anywhere in the audio, up to its longest', () => {
  expect(validPreviewRange('0', '15', 60)).toBe(true)
  expect(validPreviewRange('3000', '3015', 3904)).toBe(true)
  expect(validPreviewRange('3000', String(3000 + maxPreview), 3904)).toBe(true)
  expect(validPreviewRange('3000', String(3001 + maxPreview), 3904)).toBe(false)
})

test('a preview begins in the audio and ends after that', () => {
  expect(validPreviewRange('60', '75', 60)).toBe(false)
  expect(validPreviewRange('60', '75')).toBe(true)
  for (const [start, end] of [
    ['-1', '15'],
    ['5', '5'],
    ['', '15'],
    ['0', ' '],
    ['0', 'x'],
  ])
    expect(validPreviewRange(start, end, 60)).toBe(false)
})
