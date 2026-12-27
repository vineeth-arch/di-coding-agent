import { expect, test } from 'bun:test'
import * as sections from '../settings/sections'
import * as studioTabs from '../studio/studioTabs'
import { loadComponent, render } from '../settings/testRender.mjs'

let went
const { useCommandPaletteItems } = await loadComponent('./useCommandPaletteItems.ts', {
  '@tanstack/react-query': { useQuery: () => ({}) },
  '@tanstack/react-router': {
    useNavigate: () => (to) => went.push(to),
    useRouterState: () => '/new',
  },
  '@/lib/hooks/useDebouncedValue': { useDebouncedValue: (value) => value },
  '@/components/settings/sections': sections,
  '@/components/studio/studioTabs': studioTabs,
  '@/components/sidebar/sessionMarks': { SESSION_MARKS: [], threadIdFromPath: () => null, useMarkOpenThread: () => () => {} },
  '@/lib/api/search': {},
  '@/lib/clientRuntime': { clientRuntime: { capabilities: { localBackend: true } } },
  '@/lib/cloudSession': { useHasCloud: () => false, useIsCloudAdmin: () => false, useIsCloudOnly: () => false },
  '@/lib/query/keys': { keys: { threadSearch: () => [], connectionSearch: () => [] } },
}, import.meta.url)

// What typing `query` and picking the row titled `title` opens.
function pick(query, title) {
  went = []
  let items
  render(() => {
    ;({ items } = useCommandPaletteItems({
      open: true,
      query,
      onOpenChange: () => {},
      onOpenSettings: (section) => went.push(section),
      onOpenConnect: () => {},
    }))
    return null
  })
  const item = items.find((i) => i.title === title)
  if (!item) throw new Error(`no row ${title} among ${items.map((i) => i.title)}`)
  item.run()
  return went
}

test('search reaches hidden Studio pages with advanced pages off', () => {
  expect(pick('recovery', 'Recovery & History')).toEqual([{ to: '/studio', search: { tab: 'recovery' } }])
  expect(pick('developer', 'Developer Studio')).toEqual([{ to: '/studio', search: { tab: 'devstudio' } }])
})

test('search opens the one page for providers, usage and each tool', () => {
  expect(pick('quota', 'Usage, quota & spend')).toEqual(['usage'])
  expect(pick('local', 'Providers, models & local AI')).toEqual(['providers'])
  expect(pick('skills', 'Skills registry')).toEqual(['registry'])
  expect(pick('mcp', 'MCP servers')).toEqual(['mcp'])
})
