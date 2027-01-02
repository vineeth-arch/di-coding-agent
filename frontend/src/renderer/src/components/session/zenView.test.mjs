import { afterEach, expect, mock, test } from 'bun:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

globalThis.window = { jaz: undefined, addEventListener: () => {}, matchMedia: () => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} }) }
globalThis.localStorage = { getItem: () => null, setItem: () => {}, removeItem: () => {} }
globalThis.document = { documentElement: { classList: { add: () => {}, remove: () => {}, toggle: () => {}, contains: () => false }, style: { setProperty: () => {}, removeProperty: () => {} } } }

mock.module('@/lib/appearance', () => ({ useEffectsEnabled: () => false, useInlineDiffs: () => false, useInlineShellCommands: () => false }))

const { ToolDisclosure } = await import('./ToolDisclosure')
const { ActivityBlock } = await import('./ActivityBlock')
const { getVerboseTranscript, isZenToggle, toggleVerboseTranscript, toggleZenTranscript, getZenTranscript } = await import('./composerKeys')

const render = (component, props) => renderToStaticMarkup(
  createElement(QueryClientProvider, { client: new QueryClient() }, createElement(component, props)),
)
const call = (id, extra = {}) => ({ id, tool_name: 'Read', status: 'completed', raw_input: { file_path: `/repo/${id}.ts` }, ...extra })
const calls = [
  call('plain'),
  call('other'),
  call('broke', { status: 'failed' }),
  call('asked', { tool_name: 'AskUserQuestion' }),
  call('plan', { tool_name: 'ExitPlanMode' }),
  call('switch', { tool_name: undefined, kind: 'switch_mode' }),
  call('saved', { raw_output: '{"status":"error","content":[]}' }),
  call('text', { raw_output: 'Error: no such file' }),
]
const kept = ['broke', 'asked', 'plan', 'switch', 'saved', 'text']

afterEach(() => {
  if (getZenTranscript()) toggleZenTranscript()
})

test('zen hides finished tool rows, keeps failures, questions and plans, and counts the rest', () => {
  toggleZenTranscript()
  const html = render(ToolDisclosure, { calls })
  expect(html).not.toContain('/repo/plain.ts')
  expect(html).not.toContain('/repo/other.ts')
  for (const name of kept) expect(html).toContain(`/repo/${name}.ts`)
  expect(html).toContain('2 steps hidden')
  expect(html).toContain('aria-expanded="false"')
  expect(render(ToolDisclosure, { calls: [call('solo')] })).toContain('1 step hidden')
})

test('the same rows are all there outside zen and while finding in the page', () => {
  expect(render(ToolDisclosure, { calls })).toContain('/repo/plain.ts')
  expect(render(ToolDisclosure, { calls })).not.toContain('steps hidden')
  toggleZenTranscript()
  expect(render(ToolDisclosure, { calls, findActive: true })).toContain('/repo/plain.ts')
})

test('zen keeps commentary and failed calls in an activity block', () => {
  toggleZenTranscript()
  const entries = [
    { kind: 'commentary', key: 'c', text: 'Looking at the parser' },
    { kind: 'tool', key: 'a', call: call('plain') },
    { kind: 'tool', key: 'b', call: call('broke', { status: 'failed' }) },
  ]
  const html = render(ActivityBlock, { entries })
  expect(html).toContain('Looking at the parser')
  expect(html).toContain('/repo/broke.ts')
  expect(html).not.toContain('/repo/plain.ts')
  expect(html).toContain('1 step hidden')
})

test('zen and verbose are one view setting, and zen has its own chord', () => {
  toggleVerboseTranscript()
  toggleZenTranscript()
  expect([getZenTranscript(), getVerboseTranscript()]).toEqual([true, false])
  toggleVerboseTranscript()
  expect([getZenTranscript(), getVerboseTranscript()]).toEqual([false, true])
  toggleVerboseTranscript()
  expect(isZenToggle({ key: 'O', ctrlKey: true, shiftKey: true })).toBe(true)
  expect(isZenToggle({ key: 'o', ctrlKey: true })).toBe(false)
})
