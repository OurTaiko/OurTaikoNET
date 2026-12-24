import { expect, it } from 'vitest'
import type { ChartStatus, UserBase } from './api/types'
import { canManageChart, manageActions, type ManagedChart } from './chart-manage'

const chart = (status: ChartStatus = 'published', more: Partial<ManagedChart> = {}) =>
  ({ id: 'abc', ownerId: 'owner', author: 'Author', status, ...more }) as ManagedChart
const player = (id: string, isAdmin = false) => ({ id, isAdmin }) as UserBase
const owner = player('owner')
const manager = player('manager', true)

it('offers nothing to a visitor or to another player', () => {
  for (const viewer of [null, undefined, player('someone')]) {
    expect(canManageChart(chart(), viewer)).toBe(false)
    expect(manageActions(chart(), viewer)).toEqual([])
  }
})

it("lists what a chart's owner may do with it, deleting last", () => {
  expect(canManageChart(chart(), owner)).toBe(true)
  expect(manageActions(chart(), owner)).toEqual([
    'files',
    'editor',
    'information',
    'cover',
    'collaborators',
    'hidden',
    'delete',
  ])
})

it('lets only one of several owners give up their share', () => {
  const shared = chart('published', {
    ownerIds: ['owner', 'second'],
    owners: [
      { id: 'owner', nickname: 'Author' },
      { id: 'second', nickname: 'Second' },
    ],
  })
  expect(manageActions(chart(), owner)).not.toContain('leave')
  expect(manageActions(shared, player('second'))).toEqual([
    'files',
    'editor',
    'information',
    'cover',
    'collaborators',
    'leave',
    'hidden',
    'delete',
  ])
  // A manager owns no share to give up, and invites nobody.
  expect(manageActions(shared, manager)).not.toContain('leave')
})

it("gives the source's manager the chart without its owners' own choices", () => {
  expect(canManageChart(chart(), manager)).toBe(true)
  expect(manageActions(chart(), manager)).toEqual([
    'files',
    'editor',
    'information',
    'cover',
    'transfer',
    'hidden',
    'hidden-by-admin',
    'delete',
  ])
})

it("lets only a manager give a chart to someone else, and never the built-in account's", () => {
  const official = chart('published', { ownerId: '0'.repeat(32) })
  expect(manageActions(chart(), owner)).not.toContain('transfer')
  expect(manageActions(chart('hidden-by-admin'), manager)).toContain('transfer')
  expect(manageActions(official, manager)).not.toContain('transfer')
})

it('has no editor to open for a chart without files', () => {
  expect(manageActions(chart('published', { hasFiles: false }), manager)).toEqual([
    'files',
    'information',
    'cover',
    'transfer',
    'hidden',
    'hidden-by-admin',
    'delete',
  ])
})

it('leaves publishing to the status notice', () => {
  const moves = (status: ChartStatus, viewer: UserBase) =>
    manageActions(chart(status), viewer).filter(
      (action) => action === 'hidden' || action === 'hidden-by-admin',
    )
  expect(manageActions(chart('draft'), owner)).not.toContain('published')
  expect(moves('draft', owner)).toEqual([])
  expect(moves('hidden', owner)).toEqual([])
  expect(moves('hidden', manager)).toEqual(['hidden-by-admin'])
  // Hidden by a manager: its owners still manage the rest of it.
  expect(moves('hidden-by-admin', owner)).toEqual([])
  expect(manageActions(chart('hidden-by-admin'), owner)).toContain('delete')
  expect(moves('hidden-by-admin', manager)).toEqual(['hidden'])
})
