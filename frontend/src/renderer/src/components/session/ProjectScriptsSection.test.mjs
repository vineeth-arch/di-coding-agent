import { expect, mock, test } from 'bun:test'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

// The preview opener lives in the markdown module, which needs a real DOM.
mock.module('./MessageMarkdown', () => ({ usePreviewLink: () => null }))
mock.module('@/lib/appearance', () => ({ useEffectsEnabled: () => false }))

globalThis.window ??= { addEventListener: () => {}, matchMedia: () => ({ matches: false, addEventListener: () => {} }) }
globalThis.localStorage ??= { getItem: () => null }
const { ProjectScriptsSection } = await import('./ProjectScriptsSection')

const render = (data) => {
  const client = new QueryClient()
  client.setQueryData(['project-scripts', 'thread'], { folder: '/repo', saved: {}, commands: [], runs: [], ...data })
  return renderToStaticMarkup(
    createElement(QueryClientProvider, { client }, createElement(ProjectScriptsSection, { session: { id: 'thread' } })),
  )
}
const command = (id, name) => ({ id, name, source: 'package.json', command: `npm run ${name}`, text: name, approved: false })

test('offers to run what is idle and to stop and open what runs', () => {
  const html = render({
    commands: [command('setup', 'setup'), command('dev:web', 'web')],
    runs: [{ id: 'dev:web', folder: '/repo', command: 'npm run web', started_at: '2026-01-01T10:00:00Z', status: 'running', addresses: ['http://localhost:5173'] }],
  })
  expect(html).toContain('aria-label="Run setup"')
  expect(html).toContain('aria-label="Stop web"')
  expect(html).not.toContain('aria-label="Run web"')
  expect(html).toContain('href="http://localhost:5173"')
})

test('shows the exit code and the end of the output of a failed command', () => {
  const html = render({
    commands: [command('dev:web', 'web')],
    runs: [{ id: 'dev:web', folder: '/repo', command: 'npm run web', started_at: '2026-01-01T10:00:00Z', status: 'failed', exit_code: 3, tail: 'boom' }],
  })
  expect(html).toContain('Failed with exit code 3')
  expect(html).toContain('boom')
  expect(html).toContain('aria-label="Run web"')
})
