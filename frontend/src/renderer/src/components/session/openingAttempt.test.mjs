import { beforeEach, expect, test } from 'bun:test'

const stored = new Map()
let broken = false
const storage = {
  getItem: (key) => key === 'jaz.telemetry.enabled' ? 'false' : stored.get(key) ?? null,
  setItem: (key, value) => {
    if (broken) throw new Error('QuotaExceededError')
    stored.set(key, value)
  },
  removeItem: (key) => stored.delete(key),
}
globalThis.window = { jaz: undefined, location: { origin: 'http://localhost' }, localStorage: storage, addEventListener: () => {} }
globalThis.localStorage = storage
globalThis.sessionStorage = storage

const { submitNewSession } = await import('@/routes/-newSessionSubmission')
const { storedOpeningAttempt } = await import('./openingAttempt')
const { readStoredDraft, writeStoredDraft, discardDraft } = await import('./useComposerDraft')

let requests = []
let down = true
beforeEach(() => {
  stored.clear()
  broken = false
  requests = []
  down = true
  globalThis.fetch = async (input, init) => {
    const { pathname } = new URL(String(input))
    if (init?.method === 'POST' && pathname === '/v1/threads') {
      requests.push(JSON.parse(init.body))
      if (down) throw new TypeError('connection reset')
      return Response.json({ id: 'thread', backend: 'local' })
    }
    if (pathname === '/v1/threads/thread/turns') {
      requests.push(JSON.parse(init.body))
      return Response.json({ turn: { id: 'turn' }, queued: false })
    }
    return Response.json({ error: 'unavailable' }, { status: 503 })
  }
})

// A reload keeps only what reached storage.
const send = (draftKey, text, attempt = storedOpeningAttempt(draftKey)) =>
  submitNewSession({ agent: 'claude' }, text, {}, () => {}, attempt)

test('a first message resent after a reload keeps its ID, so the server makes one thread', async () => {
  await expect(send('new', 'build it')).rejects.toThrow()
  down = false
  await send('new', 'build it')
  const [first, again] = requests
  expect(again.idempotency_key).toBe(first.idempotency_key)
  expect(again.client_message_id).toBe(first.client_message_id)
  // Accepted: nothing is left to resend, and the same words are a new message.
  expect([...stored.keys()].filter((key) => key.startsWith('jaz.composer.opening'))).toEqual([])
  await send('new', 'build it')
  expect(requests.at(-1).client_request_id ?? requests.at(-1).idempotency_key).not.toBe(first.idempotency_key)
})

test('a first message with a key comes back after a reload and leaves nothing once delivered', async () => {
  const text = 'deploy with ghp' + '_' + 'Ab3dEf9GhJ2kLm5NpQ7rSt1UvW4xYz8'
  writeStoredDraft('new-secret', 'local', { text, tokens: new Map() })
  await expect(send('new-secret', text)).rejects.toThrow()
  // The reload: memory is gone, only the delivery copy remains.
  stored.delete('new-secret')
  storedOpeningAttempt('new-secret')
  expect(readStoredDraft('new-secret', 'local').text).toBe(text)
  down = false
  await send('new-secret', text)
  discardDraft('new-secret', 'local')
  expect([...stored.values()].join('')).not.toContain('ghp' + '_')
})

test('blocked storage does not stop the send', async () => {
  broken = true
  down = false
  await send('new', 'hello')
  expect(requests.length).toBeGreaterThan(0)
})
