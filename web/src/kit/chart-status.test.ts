import { expect, it } from 'vitest'
import { statusMoves } from './chart-status'

it('offers the changes of status the API allows the viewer', () => {
  expect(statusMoves('draft', false)).toEqual(['published'])
  expect(statusMoves('draft', true)).toEqual(['published'])
  expect(statusMoves('published', false)).toEqual(['hidden'])
  expect(statusMoves('published', true)).toEqual(['hidden', 'hidden-by-admin'])
  expect(statusMoves('hidden', false)).toEqual(['published'])
  expect(statusMoves('hidden', true)).toEqual(['published', 'hidden-by-admin'])
  // Hidden by a manager: its owners can do nothing with it.
  expect(statusMoves('hidden-by-admin', false)).toEqual([])
  expect(statusMoves('hidden-by-admin', true)).toEqual(['published', 'hidden'])
})
