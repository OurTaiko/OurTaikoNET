import { expect, it } from 'vitest'
import { ownerFirst, toggleOwner } from './chart-owners-dialog'

const owners = [{ id: 'a' }, { id: 'b' }, { id: 'c' }]

it('adds a user at the end and takes an owner out', () => {
  expect(toggleOwner(owners, { id: 'd' }).map((o) => o.id)).toEqual(['a', 'b', 'c', 'd'])
  expect(toggleOwner(owners, { id: 'b' }).map((o) => o.id)).toEqual(['a', 'c'])
})

it('puts an owner first and keeps the others in their order', () => {
  expect(ownerFirst(owners, 'c').map((o) => o.id)).toEqual(['c', 'a', 'b'])
  expect(ownerFirst(owners, 'a')).toEqual(owners)
})
