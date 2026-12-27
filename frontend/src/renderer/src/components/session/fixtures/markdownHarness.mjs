import { mock } from 'bun:test'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement } from 'react'
import * as markdownModule from 'react-markdown'
import { installDom } from './fakeDom.mjs'

// Mounts MessageMarkdown and records the source length of every Markdown draw.
export const draws = []
const Markdown = markdownModule.default
const { defaultUrlTransform } = markdownModule
mock.module('react-markdown', () => ({
  default: (props) => {
    draws.push(props.children.length)
    return Markdown(props)
  },
  defaultUrlTransform,
}))
mock.module('@/lib/clientRuntime', () => ({
  DEFAULT_API_BASE_URL: 'http://127.0.0.1:1',
  clientRuntime: { platform: 'browser', defaultApiBaseUrl: () => 'https://jaz.example' },
  backendFetch: (url, init) => globalThis.fetch(url, init),
  backendTransportUrl: (url) => url,
  openExternal: () => {},
}))
mock.module('@/lib/theme', () => ({ useTheme: () => ({ resolved: 'light' }) }))
mock.module('@/lib/api/skills', () => ({ skillsQuery: () => ({ queryKey: ['skills'], queryFn: async () => [] }) }))
mock.module('../mentions', () => ({ MentionPill: () => null }))
mock.module('../CodeBlock', () => ({ CodeBlock: ({ children }) => createElement('pre', null, children) }))

export async function mountMessage() {
  const document = installDom()
  globalThis.localStorage = { getItem: () => null }
  const { createRoot } = await import('react-dom/client')
  const { flushSync } = await import('react-dom')
  const { MessageMarkdown } = await import('../MessageMarkdown')
  const container = document.createElement('div')
  const root = createRoot(container)
  const client = new QueryClient()
  client.setQueryData(['skills'], [])
  return {
    container,
    show: (text) => flushSync(() => root.render(createElement(QueryClientProvider, { client }, createElement(MessageMarkdown, { text })))),
    unmount: () => root.unmount(),
  }
}
