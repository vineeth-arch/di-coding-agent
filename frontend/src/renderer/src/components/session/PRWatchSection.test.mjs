import { expect, test } from 'bun:test'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

const previousWindow = globalThis.window
const previousStorage = globalThis.localStorage
globalThis.window ??= { addEventListener: () => {} }
globalThis.localStorage ??= { getItem: () => null }
const { PRWatchSection } = await import('./PRWatchSection')
globalThis.window = previousWindow
globalThis.localStorage = previousStorage

const render = (watch) => {
  const client = new QueryClient()
  client.setQueryData(['pr-watch', 'thread'], { on: false, wakes_used: 0, wakes_allowed: 3, state: 'off', ...watch })
  return renderToStaticMarkup(createElement(QueryClientProvider, { client }, createElement(PRWatchSection, { session: { id: 'thread' } })))
}
const on = { on: true, repo: 'o/r', number: 3, url: 'https://github.com/o/r/pull/3', state: 'watching' }

test('is a switched-off switch that says what it does', () => {
  const html = render({})
  expect(html).toContain('role="switch" aria-label="Watch this pull request" aria-checked="false"')
  expect(html).toContain('Wakes this thread when checks fail')
  expect(html).not.toContain('wake-ups used')
})

test('shows the pull request, wake-ups used, last check and error', () => {
  const html = render({ ...on, wakes_used: 2, last_check: '2026-01-01T10:00:00Z', last_error: 'gh pr view: offline' })
  expect(html).toContain('aria-checked="true"')
  expect(html).toContain('href="https://github.com/o/r/pull/3"')
  expect(html).toContain('2 of 3 wake-ups used')
  expect(html).toContain('Last check')
  expect(html).toContain('gh pr view: offline')
  expect(html).not.toContain('Reset')
})

test('offers a reset once the wake-ups are used up', () => {
  const html = render({ ...on, wakes_used: 3, state: 'limit' })
  expect(html).toContain('No more wake-ups')
  expect(html).toContain('Reset')
})
