import { QueryClient } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import { playerQueries, type ScoreFilter } from './queries'

afterEach(() => vi.unstubAllGlobals())

it('asks for a kind of play only when one was chosen', async () => {
  const asked: string[] = []
  vi.stubGlobal('fetch', async (input: string | URL | Request) => {
    asked.push(String(input instanceof Request ? input.url : input))
    return Response.json({ items: [], total: 0 })
  })
  const filter: ScoreFilter = { view: 'best', sort: 'level', source: 'all', page: 1 }
  const client = new QueryClient()
  for (const twoPlayer of [undefined, true, false])
    await client.fetchQuery(playerQueries.scores('a', { ...filter, twoPlayer }))
  client.clear()
  const address = '/api/v2/users/a/scores?view=best&sort=level&source=all&page=1'
  expect(asked).toEqual([address, address + '&twoPlayer=true', address + '&twoPlayer=false'])
})
