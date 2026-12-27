import { beforeEach, expect, test } from 'bun:test'
import { createElement } from 'react'
import { loadComponent, render } from '../settings/testRender.mjs'

let marked
const popover = { ContextMenu: () => null, MenuRow: () => null, Popover: ({ trigger }) => trigger }
const nothing = () => null
const api = { setSessionMark: async (id, mark) => (marked.push([id, mark]), { user_mark: mark }) }
const sessionMarks = await loadComponent('./sessionMarks.tsx', {
  '@tanstack/react-query': { useQueryClient: () => ({}) },
  '@/components/ui/toast': { useToast: () => () => {} },
  '@/lib/api/sessions': api,
  '@/lib/query/invalidate': { invalidateSessionLists: async () => {} },
  '@/lib/query/keys': {},
}, import.meta.url)

const { SessionRow } = await loadComponent('./SessionRow.tsx', {
  '@tanstack/react-query': { useQuery: () => ({}), useMutation: () => ({ mutate() {} }), useQueryClient: () => ({}) },
  '@tanstack/react-router': {
    Link: ({ children }) => createElement('a', null, children({ isActive: false })),
    useLocation: () => '/',
    useNavigate: () => () => {},
  },
  './RuntimeBadge': { RuntimeBadge: nothing },
  './threadDrop': { useMoveThread: () => () => {} },
  '@/components/sidebar/SessionHoverDetails': {},
  '@/components/sidebar/SidebarScroll': {},
  '@/components/ui/Button': {},
  '@/components/ui/HoverCard': { HoverCard: ({ children }) => children },
  '@/components/ui/Input': {},
  '@/components/ui/KeyboardShortcut': {},
  '@/components/ui/Modal': {},
  '@/components/ui/Popover': popover,
  '@/components/ui/toast': { useToast: () => () => {} },
  '@/components/ui/WorkingMatrix': {},
  '@/lib/api/projects': {},
  '@/lib/api/sessions': api,
  '@/lib/cloudSession': { useIsCloudViewer: () => false },
  '@/lib/hooks/useContextMenuTrigger': { useContextMenuTrigger: () => ({}) },
  '@/lib/threadProgress': { useThreadProgress: () => null },
  '@/lib/query/invalidate': { invalidateSessionLists: async () => {} },
  '@/lib/query/keys': {},
}, import.meta.url)

const { SessionTitlebar } = await loadComponent('../session/SessionTitlebar.tsx', {
  '@/components/ui/IconButton': {},
  '@/components/ui/Popover': popover,
  '@/components/session/SidePanelControl': {},
  '@/components/session/SidePanelTabs': {},
  '@/components/session/EnvironmentPopover': {},
  '@/components/session/TokenStats': { TokenStats: nothing },
  '@/components/session/CloudThreadControls': { CloudThreadControls: nothing },
  '@/components/share/ThreadShareButton': {},
  '@/components/session/ThreadModelPicker': { ThreadModelPicker: nothing },
  '@/components/sidebar/sessionMarks': sessionMarks,
  '@/lib/titlebar': { useTitlebarSlot: (node) => (titlebar = node), useTitlebarActions: () => {} },
}, import.meta.url)

let titlebar
const session = (more = {}) => ({ id: 'thread', title: 'Thread', status: 'idle', created_at: '2026-12-08T09:00:00Z', ...more })
const event = (more = {}) => ({ preventDefault() {}, stopPropagation() {}, currentTarget: { getBoundingClientRect: () => ({ left: 0, bottom: 0 }) }, ...more })
const row = (more) => render(SessionRow, { session: session(more), reserveIconSpace: false })
function pill(more) {
  render(SessionTitlebar, { session: session(more), panel: { tabs: [] } })
  return render(() => titlebar)
}

beforeEach(() => {
  marked = []
})

test('one click marks an unmarked thread done, from the row and from the titlebar', async () => {
  row().control('Not done — click to mark as done').onClick(event())
  pill({ id: 'other' }).control('Thread status: Not done').onClick(event())
  expect(marked).toEqual([['thread', 'done'], ['other', 'done']])
  await settled()
})

// The real mark store keeps a picked mark until its request settles.
const settled = () => new Promise((resolve) => setTimeout(resolve))

test('shift-click, and a marked thread, open the choices instead of changing the mark', () => {
  row().control('Not done — click to mark as done').onClick(event({ shiftKey: true }))
  row({ user_mark: 'done' }).control('Status: Done').onClick(event())
  pill({ user_mark: 'done' }).control('Thread status: Done').onClick(event())
  expect(marked).toEqual([])
})
