import { beforeEach, expect, test, vi } from 'vitest'
import { modelForm } from './model-thumbnail'

const createHands = vi.hoisted(() => vi.fn())
vi.mock('otview/hands', () => ({ createHands }))

const file = new File(['glb'], 'me.glb')
const hands = () => ({
  canvas: {},
  resize: vi.fn(),
  play: vi.fn(),
  setView: vi.fn(),
  draw: vi.fn(),
  dispose: vi.fn(),
})

beforeEach(() => {
  createHands.mockReset()
  vi.stubGlobal('location', new URL('https://net.ourtaiko.org/me/models'))
  vi.stubGlobal('document', {
    createElement: () => ({
      getContext: () => ({ drawImage: vi.fn() }),
      toBlob: (done: (image: Blob) => void) => done(new Blob(['picture'])),
    }),
  })
})

test('a model is sent with its picture', async () => {
  const made = hands()
  createHands.mockResolvedValue(made)
  const form = await modelForm(file, { name: 'Me' })
  expect((form.get('model') as File).name).toBe('me.glb')
  expect(form.get('name')).toBe('Me')
  expect(await (form.get('thumbnail') as File).text()).toBe('picture')
  expect(made.dispose).toHaveBeenCalled()
})

test('a browser that cannot draw still sends the model', async () => {
  createHands.mockRejectedValue(new Error('no WebGL'))
  const form = await modelForm(file, { note: 'new' })
  expect(form.has('model')).toBe(true)
  expect(form.get('note')).toBe('new')
  expect(form.has('thumbnail')).toBe(false)
})

test('whoever stands in for an unusable model is not its picture', async () => {
  const made = hands()
  createHands.mockImplementation(({ onPersonFailed }) => {
    onPersonFailed(new Error('no wrist'))
    return Promise.resolve(made)
  })
  expect((await modelForm(file, {})).has('thumbnail')).toBe(false)
  expect(made.dispose).toHaveBeenCalled()
})
