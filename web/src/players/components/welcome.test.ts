import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { Welcome } from './welcome'

it('pairs the two libraries on phones and gives the game its own row', () => {
  const client = new QueryClient()
  client.setQueryData(['session'], { user: null })
  const html = renderToStaticMarkup(
    createElement(QueryClientProvider, { client }, createElement(Welcome)),
  )
  client.clear()

  expect(html).toContain('grid-cols-2')
  const links = [...html.matchAll(/<a href="([^"]+)"[^>]*>/g)]
  expect(links.map((link) => link[1])).toEqual([
    '/fanmade/',
    '/official/',
    'https://play.ourtaiko.org/',
  ])
  expect(links.map((link) => link[0].includes('col-span-full'))).toEqual([false, false, true])
})
