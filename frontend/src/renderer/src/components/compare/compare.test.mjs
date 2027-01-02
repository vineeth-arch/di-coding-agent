import { expect, mock, test } from 'bun:test'
import { fakeBody, fire } from '../session/fakeDom'

const values = new Map()
globalThis.localStorage = {
  getItem: (key) => values.get(key) ?? (key === 'jaz.telemetry.enabled' ? 'false' : null),
  setItem: (key, value) => values.set(key, String(value)),
  removeItem: (key) => values.delete(key),
}
Object.assign(globalThis.window, { jaz: undefined, location: { origin: 'http://localhost' }, localStorage: globalThis.localStorage, matchMedia: () => ({ matches: true, addEventListener() {}, removeEventListener() {} }) })
document.documentElement.classList = { toggle() {}, add() {}, remove() {}, contains: () => false }

mock.module('@/components/session/MessageMarkdown', () => ({ MessageMarkdown: ({ text }) => text }))
const { createElement: h } = await import('react')
// The dialog's own focus handling needs a real DOM.
mock.module('@/components/ui/Modal', () => ({ Modal: ({ open, title, children, footer }) => (open ? h('div', null, title, children, footer) : null) }))

const { duplicatePairs, columnState } = await import('./model')
const { startComparison, startChoice } = await import('./start')

/** A backend that dedupes new threads by request ID, as the real one does. */
function backend({ refuse = '', lose = '' } = {}) {
  const state = { threads: new Map(), records: {}, choices: [], requests: [], archived: [], lost: false }
  globalThis.fetch = async (input, init) => {
    const { pathname } = new URL(String(input))
    const body = JSON.parse(String(init?.body ?? '{}'))
    state.requests.push({ method: init?.method ?? 'GET', path: pathname, body })
    if (pathname === '/v1/di/compare') return Response.json(state.records[body.id] ??= body)
    if (pathname.includes('/choices/')) {
      const [, , , , id, , index] = pathname.split('/')
      state.choices[Number(index)] = body
      Object.assign(state.records[id].choices[Number(index)], body)
      return Response.json(state.records[id])
    }
    if (pathname === '/v1/threads') {
      if (body.agent === refuse) return Response.json({ error: 'Paid API use is off' }, { status: 403 })
      if (!state.threads.has(body.idempotency_key)) state.threads.set(body.idempotency_key, `${body.agent}-${state.threads.size}`)
      if (body.agent === lose && !state.lost) {
        state.lost = true
        return Response.json({ error: 'lost response' }, { status: 504 })
      }
      return Response.json({ id: state.threads.get(body.idempotency_key), slug: 's' })
    }
    if (pathname.endsWith('/turns')) return Response.json({ id: 'ok' })
    throw new Error(`unexpected request ${pathname}`)
  }
  return state
}

const agents = ['claude', 'codex', 'opencode']
const start = (draftKey, text = 'fix it') => startComparison({
  draftKey,
  directory: '/work/app',
  choices: agents.map((agent) => ({ agent })),
  submission: { inputs: agents.map((agent) => ({ runtime: 'acp', agent, worktree: true })), text, options: {}, files: 0 },
})

test('identical agent and model pairs are refused', () => {
  expect(duplicatePairs([{ agent: 'claude', model: 'a' }, { agent: 'claude', model: 'a', reasoning_effort: 'high' }])).toBe(true)
  expect(duplicatePairs([{ agent: 'claude', model: 'a' }, { agent: 'claude', model: 'b' }])).toBe(false)
})

test('a refused model does not stop the others, and stays refused on retry', async () => {
  const server = backend({ refuse: 'codex' })
  const { id, started, settled } = await start('refused')
  expect(await started).toBe(true)
  await settled
  expect(server.choices).toEqual([{ thread_id: 'claude-0' }, { error: 'Paid API use is off' }, { thread_id: 'opencode-1' }])
  await expect(startChoice(id, 1)).rejects.toThrow('Paid API use is off')
  expect(server.threads.size).toBe(2)
  expect(server.requests.filter((r) => r.path === '/v1/threads').every((r) => r.body.worktree)).toBe(true)
})

test('retrying after a lost reply makes no second thread', async () => {
  const server = backend({ lose: 'codex' })
  const { id, settled } = await start('lost')
  await settled
  expect(server.choices[1]).toEqual({ error: 'lost response' })
  await startChoice(id, 1)
  expect(server.threads.size).toBe(3)
  expect(server.choices[1].thread_id).toStartWith('codex-')
})

test('a prompt is stored only while a model still needs it, and only for the latest comparisons', async () => {
  const stored = () => JSON.stringify([...values])
  const server = backend({ lose: 'codex' })
  const { id, settled } = await start('stored', 'a stored prompt')
  await settled
  expect(stored()).toContain('a stored prompt')
  await startChoice(id, 1)
  expect(server.choices[1].thread_id).toStartWith('codex-')
  expect(stored()).not.toContain('a stored prompt')

  backend({ refuse: 'codex' })
  for (let i = 0; i < 8; i++) await (await start('many', `refused prompt ${i}`)).settled
  expect(stored().match(/refused prompt/g).length).toBeLessThan(8 * 2)
  expect(stored()).not.toContain('refused prompt 0')
  expect(stored()).toContain('refused prompt 7')
})

test('sending again after nothing started keeps the comparison', async () => {
  const server = backend({ refuse: 'claude' })
  const only = () => startComparison({
    draftKey: 'none',
    directory: '/work/app',
    choices: [{ agent: 'claude' }],
    submission: { inputs: [{ runtime: 'acp', agent: 'claude' }], text: 'x', options: {}, files: 0 },
  })
  const first = await only()
  expect(await first.started).toBe(false)
  await first.settled
  expect((await only()).id).toBe(first.id)
  expect(Object.keys(server.records)).toHaveLength(1)
})

const session = (id, status) => ({ id, status, created_at: '2026-01-01T10:00:00Z', updated_at: '2026-01-01T10:01:00Z' })
const page = (id, status) => ({
  session: session(id, status),
  messages: status === 'idle' ? [{ seq: 1, role: 'assistant', content: 'done it', blocks: [], created_at: '2026-01-01T10:01:00Z' }] : [],
  events: [],
})

test('a thread waiting on a question needs you', () => {
  const data = { ...page('t', 'running'), acp_permissions: [{ id: 'p', questions: [{ question: 'which?' }] }] }
  expect(columnState({ agent: 'a', thread_id: 't' }, data, false)).toBe('needs_you')
})

test('only a finished column can be kept, and nothing is archived before confirming', async () => {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { ToastProvider } = await import('@/components/ui/toast')
  const { sessionRepoChangesQuery } = await import('@/lib/api/threadRepo')
  const { ComparisonView } = await import('./ComparisonView')

  const calls = []
  globalThis.fetch = async (input, init) => {
    const { pathname } = new URL(String(input))
    if (init?.method === 'PUT') calls.push([pathname, JSON.parse(init.body)])
    const [, , kind, id, leaf] = pathname.split('/')
    if (kind === 'threads' && leaf === 'messages') return Response.json(client.getQueryData(['di-compare', 'thread', id]))
    if (pathname.endsWith('/repo/changes')) return Response.json({ files: [] })
    return Response.json(pathname.startsWith('/v1/di/') ? client.getQueryData(['di-compare', 'c']) : {})
  }
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, refetchInterval: false } } })
  client.setQueryData(['di-compare', 'c'], {
    id: 'c',
    prompt: 'fix it',
    created_at: '2026-01-01T10:00:00Z',
    choices: [{ agent: 'claude', thread_id: 'a' }, { agent: 'codex', thread_id: 'b' }],
  })
  client.setQueryData(['di-compare', 'thread', 'a'], page('a', 'idle'))
  client.setQueryData(['di-compare', 'thread', 'b'], page('b', 'running'))
  client.setQueryData(sessionRepoChangesQuery('b').queryKey, { files: [{ path: 'x', added: 1, deleted: 0, status: 'modified' }], total_added: 1, total_deleted: 0 })

  const host = document.createElement('div')
  fakeBody.appendChild(host)
  await act(async () => createRoot(host).render(createElement(QueryClientProvider, { client },
    createElement(ToastProvider, null, createElement(ComparisonView, { compareId: 'c', onOpen: () => {} })))))
  const buttons = (name) => fakeBody.all().filter((el) => el.tagName === 'BUTTON' && el.textContent === name)
  const click = (el) => act(async () => void fire(el, 'click'))

  expect(buttons('Keep this one')).toHaveLength(1)
  await click(buttons('Keep this one')[0])
  expect(calls).toEqual([])
  expect(fakeBody.textContent).toContain('Codex: running, 1 changed file')
  expect(fakeBody.textContent).toContain('Files Git ignores')
  await click(buttons('Keep and archive')[0])
  await act(async () => new Promise((resolve) => setTimeout(resolve, 20)))
  expect(calls).toEqual([
    ['/v1/threads/a/user-state', { user_mark: 'done' }],
    ['/v1/di/compare/c/kept', { thread_id: 'a' }],
    ['/v1/threads/b/user-state', { archived: true }],
  ])

  const settle = () => new Promise((resolve) => setTimeout(resolve, 20))
  const done = page('b', 'idle')
  await act(async () => {
    client.setQueryData(['di-compare', 'c'], (record) => ({ ...record, kept_thread_id: 'a' }))
    client.setQueryData(['di-compare', 'thread', 'b'], done)
    await settle()
  })
  // Archiving b failed, so keeping a can be finished.
  expect(buttons('Keep this one')).toHaveLength(2)
  await act(async () => {
    client.setQueryData(['di-compare', 'thread', 'b'], { ...done, session: { ...done.session, archived: true } })
    await settle()
  })
  expect(buttons('Keep this one')).toHaveLength(0)
})
