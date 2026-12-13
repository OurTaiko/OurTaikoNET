import { expect, it } from 'vitest'
import type { ChartBase } from './api/types'
import { movesIntoEvent, statusMoves } from './chart-status'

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

it('offers an event only to an owner publishing a draft', () => {
  const chart = (status: ChartBase['status']) =>
    ({ status, ownerId: 'a', ownerIds: ['a', 'b'] }) as ChartBase
  expect(movesIntoEvent(chart('draft'), 'published', 'a')).toBe(true)
  expect(movesIntoEvent(chart('draft'), 'published', 'b')).toBe(true)
  // A manager who is no owner, and a visitor.
  expect(movesIntoEvent(chart('draft'), 'published', 'c')).toBe(false)
  expect(movesIntoEvent(chart('draft'), 'published')).toBe(false)
  // Published before: it is brought back, and enters nothing.
  expect(movesIntoEvent(chart('hidden'), 'published', 'a')).toBe(false)
  expect(movesIntoEvent(chart('published'), 'hidden', 'a')).toBe(false)
})
