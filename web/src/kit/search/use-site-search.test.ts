import { QueryClient } from '@tanstack/react-query'
import { afterEach, expect, it } from 'vitest'
import { chartKeys } from '../queries/charts'
import { isSongName, searchSources } from './use-site-search'

const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } })
afterEach(() => client.clear())

function songs(q: string, official: object[], fanmade: object[]) {
  for (const [i, items] of [official, fanmade].entries())
    client.setQueryData(
      chartKeys.list({ q, page: 1, pageSize: 4, order: 'relevance' }, false, searchSources[i]),
      { items, total: items.length },
    )
}

it('knows a text that is a song of either source by its whole name, in any language', async () => {
  songs('消息', [], [{ title: 'Message', titleTranslations: { zh: '消息' } }])
  expect(await isSongName(client, ' 消息 ', 4)).toBe(true)
  songs('称号', [{ title: '称号の歌', titleTranslations: {} }], [])
  expect(await isSongName(client, '称号', 4)).toBe(false)
})
