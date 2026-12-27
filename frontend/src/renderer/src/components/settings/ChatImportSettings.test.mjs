import { expect, test } from 'bun:test'
import { loadComponent, render } from './testRender.mjs'

let list
let mutation
let options
const posted = []
const el = (tag) => ({ children, ...props }) => ({ $$typeof: Symbol.for('react.transitional.element'), type: tag, key: null, ref: null, props: { ...props, children } })

const { ChatImportSettings } = await loadComponent('./ChatImportSettings.tsx', {
  '@tanstack/react-query': {
    useInfiniteQuery: () => list,
    useMutation: (given) => {
      options = given
      return mutation
    },
    useQueryClient: () => ({ invalidateQueries: () => {} }),
  },
  '@tanstack/react-router': {
    Link: ({ children, to, params, ...props }) => el('a')({ ...props, href: to.replace('$sessionId', params.sessionId), children }),
  },
  '@/lib/api/client': {
    get: async () => ({}),
    post: async (_path, { ids }) => {
      posted.push(ids)
      if (ids[0] === 'gone') throw new Error('unknown chat')
      return { results: [{ id: ids[0], thread_id: `t-${ids[0]}`, skipped_lines: 2 }] }
    },
  },
  '@/components/ui/Button': { Button: el('button') },
  '@/components/ui/Checkbox': { Checkbox: el('input') },
  '@/components/ui/SearchField': { SearchField: el('input') },
  '@/components/ui/Skeleton': { SkeletonRows: () => 'loading rows' },
  '@/lib/hooks/useDebouncedValue': { useDebouncedValue: (value) => value },
  '@/lib/query/keys': { keys: { sidebarSessions: ['sidebar'] } },
})

const chat = (id, extra) => ({ id, agent: 'claude', title: `Chat ${id}`, folder: '/work', date: '2025-03-01T10:00:00Z', messages: 3, ...extra })
const view = (chats, extra = {}) => {
  list = { data: { pages: [{ chats }] }, isPending: false, ...extra }
  mutation = { isPending: false, mutate: () => {} }
  return render(ChatImportSettings, { onOpenThread: () => {} })
}

test('offers new chats for selection and links the imported ones', () => {
  const page = view([chat('a'), chat('b', { thread_id: 't-b' })])
  expect(page.control('Select Chat a').checked).toBe(false)
  expect(() => page.control('Select Chat b')).toThrow()
  expect(page.html).toContain('href="/sessions/t-b"')
  expect(page.html).toContain('Import 0 chats')
})

test('says when there is nothing to show', () => {
  expect(view([]).html).toContain('No chats found.')
})

test('imports one chat at a time and keeps going after a failure', async () => {
  view([chat('a')])
  const results = await options.mutationFn([chat('a'), chat('gone'), chat('c')])
  expect(posted).toEqual([['a'], ['gone'], ['c']])
  expect(results.map((r) => [r.title, r.thread_id, r.error])).toEqual([
    ['Chat a', 't-a', undefined],
    ['Chat gone', undefined, 'unknown chat'],
    ['Chat c', 't-c', undefined],
  ])

  list = { data: { pages: [{ chats: [] }] } }
  mutation = { isPending: false, data: results, mutate: () => {} }
  const html = render(ChatImportSettings, { onOpenThread: () => {} }).html
  expect(html).toContain('Imported 2 chats. Skipped 4 broken lines. 1 failed.')
  expect(html).toContain('href="/sessions/t-a"')
  expect(html).toContain('unknown chat')
})
