import { beforeEach, expect, test } from 'bun:test'
import { QueryClient } from '@tanstack/react-query'

const stored = new Map()
let full = false
const storage = {
  getItem: (key) => key === 'jaz.telemetry.enabled' ? 'false' : stored.get(key) ?? null,
  removeItem: (key) => stored.delete(key),
  setItem: (key, value) => {
    if (full) throw new Error('QuotaExceededError')
    stored.set(key, value)
  },
}
globalThis.window = { jaz: undefined, location: { origin: 'http://localhost' }, localStorage: storage }
globalThis.localStorage = storage

const { deliverMessage, newOutboxSend } = await import('./messageDelivery')
const { outbox, putOutboxMessage, removeOutboxMessages, setOutboxScope } = await import('./outbox')

// Closing and reopening the app keeps only what reached storage.
const reload = (scope = 'me') => {
  setOutboxScope('')
  setOutboxScope(scope)
}
const send = (id, patch) => ({ ...newOutboxSend(id, {}, 0), id, ...patch })

beforeEach(() => {
  full = false
  stored.clear()
  reload()
})

test('a send whose reply was lost is retried after a reload under the same ID, leaving one message', async () => {
  const saved = []
  let down = true
  globalThis.fetch = async (input, init) => {
    const { pathname } = new URL(String(input))
    if (pathname === '/v1/threads/thread/turns') {
      const body = JSON.parse(init.body)
      if (!saved.includes(body.client_request_id)) saved.push(body.client_request_id)
      if (down) throw new TypeError('connection reset')
      return Response.json({ turn: { id: 'turn' }, replayed: true, queued: false })
    }
    return Response.json({ error: 'unavailable' }, { status: 503 })
  }
  const deliver = (entry) => deliverMessage({
    queryClient: new QueryClient(), sessionId: 'thread', entry, signal: new AbortController().signal,
  })
  const entry = newOutboxSend('hello', { planRequested: true }, 0)
  await deliver(entry)
  reload()
  const [restored] = outbox('thread')
  expect(restored).toMatchObject({ id: entry.id, state: 'failed', text: 'hello', options: { planRequested: true } })
  down = false
  await deliver(restored)
  expect(saved).toEqual([entry.id])
  reload()
  expect(outbox('thread')).toEqual([])
})

test('a send interrupted by the reload comes back retryable with its uploaded attachments', () => {
  const uploaded = [{ id: 'file', name: 'a.png' }]
  putOutboxMessage('thread', send('mid', { uploaded }))
  reload()
  expect(outbox('thread')).toMatchObject([{ id: 'mid', state: 'failed', uploaded }])
  expect(outbox('thread')[0].error).toContain('confirmed')
  removeOutboxMessages('thread', ['mid'])
  reload()
  expect(outbox('thread')).toEqual([])
})

test('files that were never uploaded are reported as lost, not sent silently', () => {
  putOutboxMessage('thread', send('files', { options: { files: [new File(['x'], 'x.txt')] } }))
  reload()
  expect(outbox('thread')[0]).toMatchObject({ state: 'failed', options: {} })
  expect(outbox('thread')[0].error).toContain('text only')
})

test('one account or server never sees another\'s unsent messages', () => {
  putOutboxMessage('thread', send('mine', { state: 'failed' }))
  for (const other of ['them', '']) {
    reload(other)
    expect(outbox('thread')).toEqual([])
  }
  reload('me')
  expect(outbox('thread').map((entry) => entry.id)).toEqual(['mine'])
})

test('full or blocked storage keeps the message in memory', () => {
  full = true
  putOutboxMessage('thread', send('big'))
  expect(outbox('thread').map((entry) => entry.id)).toEqual(['big'])
})
