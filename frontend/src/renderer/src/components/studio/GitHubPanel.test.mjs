import { expect, test } from 'bun:test'
import { FakeElement, fakeBody, fire } from '../session/fakeDom'

// React reads a select's options when it mounts one.
Object.defineProperty(FakeElement.prototype, 'options', {
  configurable: true,
  get() { return this.all().filter((el) => el.tagName === 'OPTION') },
})

test('choosing another repository replaces the previous one’s lists', async () => {
  const { act, createElement: h } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { GitHubPanel } = await import('./GitHubPanel')

  globalThis.fetch = async (input) => {
    const { pathname, searchParams } = new URL(String(input))
    if (pathname === '/v1/github/status') return Response.json({ configured: true, github_login: 'me' })
    if (pathname === '/v1/github/repos') return Response.json({ repos: [{ full_name: 'a/one' }, { full_name: 'a/two' }] })
    const repo = searchParams.get('repo')
    if (pathname === '/v1/github/issues') return Response.json({ issues: [{ number: 1, title: `issue of ${repo}`, state: 'open' }] })
    if (pathname === '/v1/github/pulls') return Response.json({ pulls: [] })
    return Response.json([])
  }
  const host = document.createElement('div')
  fakeBody.appendChild(host)
  const root = createRoot(host)
  const client = new QueryClient()
  await act(async () => root.render(h(QueryClientProvider, { client }, h(GitHubPanel))))
  const settle = () => act(async () => new Promise((resolve) => setTimeout(resolve, 20)))
  const pick = async (repo) => {
    const select = host.all().find((el) => el.tagName === 'SELECT')
    select.value = repo
    await act(async () => void fire(select, 'change'))
    await settle()
  }
  await settle()
  await pick('a/one')
  await pick('a/two')

  expect(host.textContent).toContain('issue of a/two')
  expect(host.textContent).not.toContain('issue of a/one')
  await act(async () => root.unmount())
  host.parentNode.removeChild(host)
})
