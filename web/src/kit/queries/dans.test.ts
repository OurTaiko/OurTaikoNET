import { afterEach, expect, it } from 'vitest'
import { queryClient } from '../query/client'
import { danKeys, invalidateDanCards, invalidateDans } from './dans'

const kept = {
  list: danKeys.list(),
  detail: danKeys.detail('d'),
  packs: danKeys.packList(),
  pack: danKeys.pack('p'),
  changes: danKeys.changesOf('d'),
  queue: danKeys.changeQueue(),
}
const outOfDate = () =>
  Object.entries(kept)
    .filter(([, key]) => queryClient.getQueryState(key)?.isInvalidated)
    .map(([name]) => name)

const keep = () => Object.values(kept).forEach((key) => queryClient.setQueryData(key, {}))
afterEach(() => queryClient.clear())

it("asks for a course's cards again after a vote or a comment, those in the packs too", async () => {
  keep()
  await invalidateDanCards()
  expect(outOfDate()).toEqual(['list', 'packs', 'pack'])
})

// Saving, unfixing or deleting a course, or a formal pack that takes it, withdraws its request.
it('asks for everything told of the courses again after one or a pack was saved', async () => {
  keep()
  await invalidateDans()
  expect(outOfDate()).toEqual(Object.keys(kept))
})
