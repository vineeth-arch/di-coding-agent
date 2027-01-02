import { expect, test } from 'bun:test'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

const previousWindow = globalThis.window
const previousStorage = globalThis.localStorage
globalThis.window ??= { addEventListener: () => {} }
globalThis.localStorage ??= { getItem: () => null }
const { LimitWaitNotice } = await import('./LimitWaitNotice')
globalThis.window = previousWindow
globalThis.localStorage = previousStorage

const render = (wait) => {
  const client = new QueryClient()
  client.setQueryData(['limit-wait', 'thread'], wait)
  return renderToStaticMarkup(createElement(QueryClientProvider, { client }, createElement(LimitWaitNotice, { sessionId: 'thread' })))
}

test('says in local time when the chat continues, with a way to cancel', () => {
  const at = new Date()
  at.setHours(14, 30, 0, 0)
  const html = render({ resume_at: at.toISOString() })
  const time = at.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  expect(html).toContain(`Usage limit reached. This chat continues at ${time}.`)
  expect(html).toContain('Cancel')
})

test('names the day when the reset is not today', () => {
  const at = new Date(Date.now() + 3 * 24 * 60 * 60 * 1000)
  expect(render({ resume_at: at.toISOString() })).toContain(at.toLocaleDateString(undefined, { weekday: 'short' }))
})

test('says it is waiting for the network when the provider could not be reached', () => {
  const html = render({ resume_at: new Date().toISOString(), reason: 'network' })
  expect(html).toContain('Waiting for the network. This chat retries at')
  expect(html).not.toContain('Usage limit')
  expect(html).toContain('Cancel')
})

test('shows nothing for a thread that is not waiting', () => {
  expect(render({})).toBe('')
})
