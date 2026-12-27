import { beforeEach, expect, mock, test } from 'bun:test'
import { fakeBody, fire } from './fakeDom'

const items = new Map()
let full = false
globalThis.localStorage = {
  getItem: (key) => items.get(key) ?? null,
  setItem: (key, value) => {
    if (full) throw new Error('quota')
    items.set(key, value)
  },
  removeItem: (key) => items.delete(key),
}
let viewer = false
mock.module('@/lib/cloudSession', () => ({ useIsCloudViewer: () => viewer }))
mock.module('@/components/session/HighlightedCode', () => ({
  useSyntaxHighlightedLines: () => null,
  HighlightedCodeLine: ({ text }) => text,
}))
const toasts = []
mock.module('@/components/ui/toast', () => ({ useToast: () => (message) => toasts.push(message) }))

const { act, createElement } = await import('react')
const { createRoot } = await import('react-dom/client')
const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
const { CodeDiffPanel } = await import('./CodeDiffPanel')
const { saveDiffComment, readDiffComments } = await import('./diffCommentStore')
const { readStoredDraft } = await import('./useComposerDraft')
const { sessionRepoQuery, sessionRepoChangesQuery, sessionRepoFileDiffQuery } = await import('@/lib/api/threadRepo')

beforeEach(() => {
  viewer = false
  full = false
  toasts.length = 0
})

const renamed = { path: 'new.ts', old_path: 'old.ts', status: 'renamed', added: 1, deleted: 1 }
const other = { path: 'b.ts', status: 'modified', added: 1, deleted: 0 }

async function mount(thread, files = [other, renamed], cloud = false) {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, refetchInterval: false, retry: false } } })
  const repo = cloud ? 'app' : ''
  client.setQueryData(sessionRepoQuery(thread, cloud).queryKey, { git: true, repos: cloud ? [{ repo }] : [] })
  client.setQueryData(sessionRepoChangesQuery(thread, repo, cloud).queryKey, { files, base: 'abc', total_added: 1, total_deleted: 0 })
  const patches = { 'b.ts': '@@ -1,1 +1,2 @@\n first\n+second\n', 'new.ts': '@@ -1,2 +1,2 @@\n top\n-was\n+now\n' }
  for (const file of files) {
    client.setQueryData(sessionRepoFileDiffQuery(thread, file, 'abc', repo, cloud).queryKey, { patch: patches[file.path], path: file.path, previews: [] })
  }
  const host = document.createElement('div')
  fakeBody.appendChild(host)
  await act(async () => createRoot(host).render(createElement(QueryClientProvider, { client },
    createElement(CodeDiffPanel, { sessionId: thread, visible: true, isCloud: cloud, onSelectRepo: () => {} }),
  )))
  const all = () => host.all()
  return {
    text: () => host.textContent,
    add: () => all().find((el) => el.tagName === 'BUTTON' && /^Add \d+ comments? to message$/.test(el.textContent)),
    lines: () => all().filter((el) => el.hasAttribute('data-line')),
  }
}

const click = (el) => act(async () => void fire(el, 'click'))
const draft = (thread) => readStoredDraft(`jaz.sessionDraft.${thread}`, 'local')?.text
const comment = (id, path, side, start, line) => ({ id, path, side, start, end: start, lines: [line], body: `body ${id}` })

test('comments go into the thread composer, placed against the current diff, and are then cleared', async () => {
  items.set('jaz.sessionDraft.one', JSON.stringify({ text: 'please', tokens: [] }))
  saveDiffComment('one:', comment('1', 'new.ts', 'new', 9, 'now'))
  saveDiffComment('one:', comment('2', 'old.ts', 'old', 2, 'was'))
  saveDiffComment('one:', comment('3', 'gone.ts', 'new', 4, 'lost'))
  const view = await mount('one')
  // new.ts is not the expanded file, yet its comments are placed.
  expect(view.text()).toContain('2 comments')
  expect(view.text()).toContain('gone.ts')
  await click(view.add())
  expect(draft('one')).toBe([
    'please',
    'new.ts:2\n```\nnow\n```\nbody 1',
    'old.ts:2 (old side)\n```\nwas\n```\nbody 2',
    'gone.ts:4 (outdated: these lines are no longer in the diff)\n```\nlost\n```\nbody 3',
  ].join('\n\n'))
  expect(readDiffComments('one:')).toEqual([])
  expect(view.add()).toBeUndefined()
  expect(toasts).toEqual(['Added 3 comments to message'])
})

test('with storage full the draft takes the comments in memory, and only then are they cleared', async () => {
  saveDiffComment('two:', comment('1', 'b.ts', 'new', 2, 'second'))
  const view = await mount('two')
  full = true
  await click(view.add())
  expect(draft('two')).toContain('b.ts:2')
  expect(readDiffComments('two:')).toEqual([])
})

test('a cloud thread comments into the same draft, and a view-only member cannot comment', async () => {
  saveDiffComment('three:app', comment('1', 'b.ts', 'new', 2, 'second'))
  const view = await mount('three', [other], true)
  await click(view.add())
  expect(draft('three')).toContain('b.ts:2')

  viewer = true
  saveDiffComment('four:app', comment('1', 'b.ts', 'new', 2, 'second'))
  const readonly = await mount('four', [other], true)
  expect(readonly.add()).toBeUndefined()
  expect(readonly.lines()).toEqual([])
})
