import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { SignInIcon } from '@phosphor-icons/react'
import { expect, it } from 'vitest'
import { BottomLink, startsSignIn } from './bottom-link'

const click = {
  button: 0,
  defaultPrevented: false,
  altKey: false,
  ctrlKey: false,
  metaKey: false,
  shiftKey: false,
}

it('shows feedback for an ordinary activation in this tab only', () => {
  expect(startsSignIn(click)).toBe(true)
  for (const key of ['altKey', 'ctrlKey', 'metaKey', 'shiftKey', 'defaultPrevented']) {
    expect(startsSignIn({ ...click, [key]: true })).toBe(false)
  }
  expect(startsSignIn({ ...click, button: 1 })).toBe(false)
})

it('keeps the sign-in destination while showing progress, without claiming the page changed', () => {
  const href = '/api/v2/auth/sso/login?returnTo=%2Fplayers'
  const html = renderToStaticMarkup(
    createElement(BottomLink, { href, icon: SignInIcon, label: 'Loading…', busy: true }),
  )
  expect(html).toContain(`href="${href}"`)
  expect(html).toContain('aria-busy="true"')
  expect(html).toContain('Loading…')
  expect(html).toContain('motion-safe:animate-spin')
  expect(html).not.toContain('aria-current')
})
