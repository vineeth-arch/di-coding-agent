import { expect, mock, test } from 'bun:test'
import { fakeBody, fakeWindow, fire } from './fakeDom'

const drawn = []
mock.module('@/components/session/HighlightedCode', () => ({
  useSyntaxHighlightedLines: () => null,
  HighlightedCodeLine: ({ text }) => {
    drawn.push(text)
    return text
  },
}))

const { act, createElement } = await import('react')
const { createRoot } = await import('react-dom/client')
const { DiffView } = await import('./DiffView')

const PATCH = '@@ -1,3 +1,4 @@\n one\n-two\n+TWO\n+more\n three\n'

async function mount(patch = PATCH, comments = [], props = {}) {
  const host = document.createElement('div')
  fakeBody.appendChild(host)
  const root = createRoot(host)
  const state = { comments, saved: [], removed: [] }
  const review = () => ({
    path: 'a.ts',
    comments: state.comments,
    save: (comment) => {
      state.saved.push(comment)
      state.comments = [...state.comments.filter((other) => other.id !== comment.id), comment]
      draw()
    },
    remove: (id) => {
      state.removed.push(id)
      state.comments = state.comments.filter((other) => other.id !== id)
      draw()
    },
  })
  let save
  let remove
  ;({ save, remove } = review())
  const draw = () => state.closed || root.render(createElement(DiffView, { patch: state.patch ?? patch, ...props, review: { path: 'a.ts', comments: state.comments, save, remove } }))
  await act(async () => draw())
  const all = () => host.all()
  return {
    host,
    unmount: () => {
      state.closed = true
      return act(async () => root.unmount())
    },
    state,
    adds: () => all().filter((el) => el.hasAttribute('data-line')),
    find: (label) => all().find((el) => el.getAttribute('aria-label') === label),
    button: (name) => all().find((el) => el.tagName === 'BUTTON' && el.textContent === name),
    text: () => host.textContent,
    redraw: (next) => act(async () => {
      state.patch = next
      draw()
    }),
  }
}

const press = (el, key, init) => act(async () => void fire(el, 'keydown', { key, ...init }))
const click = (el, init) => act(async () => void fire(el, 'click', init))
const type = (field, value) => act(async () => {
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), 'value').set.call(field, value)
  fire(field, 'input')
})
const lineComment = (id, line, start, body = 'why?') => ({ id, path: 'a.ts', side: 'new', start, end: start, lines: [line], body })

test('every line is reached with the arrow keys from a single Tab stop', async () => {
  const view = await mount()
  const adds = view.adds()
  expect(adds.map((el) => el.getAttribute('aria-label'))).toEqual([
    'Comment on new line 1',
    'Comment on old line 2',
    'Comment on new line 2',
    'Comment on new line 3',
    'Comment on new line 4',
  ])
  expect(adds.map((el) => el.tabIndex)).toEqual([0, -1, -1, -1, -1])
  await act(async () => adds[0].focus())
  await press(adds[0], 'ArrowDown')
  expect(document.activeElement).toBe(adds[1])
  expect(adds.map((el) => el.tabIndex)).toEqual([-1, 0, -1, -1, -1])
  await press(adds[1], 'ArrowUp')
  expect(document.activeElement).toBe(adds[0])
})

test('a comment is written with the keyboard, saved with Cmd+Enter and dropped with Escape', async () => {
  const view = await mount()
  const line = view.find('Comment on new line 2')
  await click(line)
  const field = view.find('Comment on new line 2 text')
  expect(document.activeElement).toBe(field)
  await type(field, 'rename this')
  let escaped
  await act(async () => {
    escaped = fire(field, 'keydown', { key: 'Escape' })
  })
  expect(escaped.defaultPrevented).toBe(true)
  expect(view.find('Comment on new line 2 text')).toBeUndefined()
  expect(view.state.saved).toEqual([])
  expect(document.activeElement).toBe(line)

  await click(line)
  await type(view.find('Comment on new line 2 text'), 'rename this')
  await press(view.find('Comment on new line 2 text'), 'Enter', { metaKey: true })
  expect(view.state.saved).toMatchObject([{ path: 'a.ts', side: 'new', start: 2, end: 2, lines: ['TWO'], body: 'rename this' }])
  expect(view.text()).toContain('rename this')
  expect(document.activeElement).toBe(line)
})

test('typed text is kept as a comment when another line is opened or the file is closed', async () => {
  const view = await mount()
  await click(view.find('Comment on new line 2'))
  await type(view.find('Comment on new line 2 text'), 'first')
  await click(view.find('Comment on new line 4'))
  expect(view.state.saved).toMatchObject([{ start: 2, body: 'first' }])
  expect(view.find('Comment on new line 4 text').value).toBe('')
  await click(view.find('Comment on new line 1'))
  expect(view.state.saved).toHaveLength(1)
  await type(view.find('Comment on new line 1 text'), 'second')
  await view.unmount()
  expect(view.state.saved).toMatchObject([{ start: 2 }, { start: 1, body: 'second' }])
})

test('Shift+arrows then Enter, Shift-click and dragging each comment a range', async () => {
  const view = await mount()
  const adds = view.adds()
  await press(adds[2], 'ArrowDown', { shiftKey: true })
  await press(adds[3], 'ArrowDown', { shiftKey: true })
  await click(adds[4])
  expect(view.find('Comment on new lines 2–4 text')).toBeDefined()
  await press(view.find('Comment on new lines 2–4 text'), 'Escape')

  await click(adds[0])
  await press(view.find('Comment on new line 1 text'), 'Escape')
  await click(adds[3], { shiftKey: true })
  expect(view.find('Comment on new lines 1–3 text')).toBeDefined()
  await press(view.find('Comment on new lines 1–3 text'), 'Escape')

  const row = (el) => el.parentNode.parentNode
  await act(async () => void fire(adds[4], 'pointerdown'))
  await act(async () => void fire(row(adds[4]), 'pointerout', { relatedTarget: row(adds[3]) }))
  await act(async () => {
    fire(row(adds[3]), 'pointerup')
    fire(fakeWindow, 'pointerup')
  })
  expect(view.find('Comment on new lines 3–4 text')).toBeDefined()
})

test('saved comments are edited and deleted, and a lost one is shown as outdated with its lines', async () => {
  const view = await mount(PATCH, [lineComment('a', 'more', 3, 'first'), lineComment('b', 'vanished', 9, 'second')])
  expect(view.text()).toContain('Outdated')
  expect(view.text()).toContain('vanished')
  await click(view.find('Edit comment on new line 3'))
  await type(view.find('Comment on new line 3 text'), 'changed')
  await click(view.button('Save'))
  expect(view.state.saved).toMatchObject([{ id: 'a', body: 'changed' }])
  await click(view.find('Delete comment on new line 9'))
  expect(view.state.removed).toEqual(['b'])
  expect(view.text()).not.toContain('vanished')
})

test('adding and typing a comment redraws no untouched row', async () => {
  const lines = Array.from({ length: 300 }, (_, index) => `+line ${index}`).join('\n')
  const view = await mount(`@@ -0,0 +1,300 @@\n${lines}\n`)
  drawn.length = 0
  await click(view.find('Comment on new line 150'))
  const field = view.find('Comment on new line 150 text')
  await type(field, 'a')
  await type(field, 'ab')
  await press(field, 'Enter', { metaKey: true })
  expect(view.state.saved).toHaveLength(1)
  expect(drawn).toEqual([])
})

test('an open comment keeps its text while the diff moves under it', async () => {
  const view = await mount()
  await click(view.find('Comment on new line 3'))
  await type(view.find('Comment on new line 3 text'), 'keep me')
  await view.redraw('@@ -1,1 +1,3 @@\n one\n+new\n+more\n')
  expect(view.find('Comment on new line 3 text').value).toBe('keep me')
  await view.redraw('@@ -1,1 +1,1 @@\n one\n')
  expect(view.find('Comment on new line 3 text').value).toBe('keep me')
})

test('a diff without review, and a binary one, offer no comments', async () => {
  expect((await mount(PATCH, [], { binary: true })).adds()).toEqual([])
  const host = document.createElement('div')
  await act(async () => createRoot(host).render(createElement(DiffView, { patch: PATCH })))
  expect(host.all().filter((el) => el.tagName === 'BUTTON')).toEqual([])
  expect(host.textContent).toContain('three')
})
