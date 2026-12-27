import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { heldBack, holdPage, leave, pageHeld } from './leave-guard'

const page = { pathname: '/dans/a/edit', search: '' }
const moves = { state: { idx: 3 }, pushState: vi.fn(), back: vi.fn() }
const settle = () => new Promise((resolve) => setTimeout(resolve))
let release = () => {}

beforeEach(() => {
  page.pathname = '/dans/a/edit'
  vi.stubGlobal('location', page)
  vi.stubGlobal('history', moves)
  vi.stubGlobal('window', { addEventListener: vi.fn(), removeEventListener: vi.fn() })
})
afterEach(() => {
  release()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

it('leaves at once a page that holds nothing', () => {
  const go = vi.fn()
  leave(go)
  expect(go).toHaveBeenCalledOnce()
  expect(heldBack()).toBe(false)
})

it('leaves a held page only after a yes, and then for good', async () => {
  let answer = false
  release = holdPage(async () => answer)
  const go = vi.fn()
  leave(go)
  await settle()
  expect(go).not.toHaveBeenCalled()
  expect(pageHeld()).toBe(true)
  answer = true
  leave(go)
  await settle()
  expect(go).toHaveBeenCalledOnce()
  expect(pageHeld()).toBe(false)
})

it('puts the address back after the back button, and goes back after a yes', async () => {
  let answer = false
  release = holdPage(async () => answer)
  page.pathname = '/dans/a'
  expect(heldBack()).toBe(true)
  expect(moves.pushState).toHaveBeenCalledWith({ idx: 3 }, '', '/dans/a/edit')
  await settle()
  expect(moves.back).not.toHaveBeenCalled()
  answer = true
  expect(heldBack()).toBe(true)
  await settle()
  expect(moves.back).toHaveBeenCalledOnce()
  // The browser has moved again, and this time nothing holds it.
  expect(heldBack()).toBe(false)
})
