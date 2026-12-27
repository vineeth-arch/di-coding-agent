import { afterEach, expect, mock, test } from 'bun:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

let inlineDiffs = false
let inlineShell = false
afterEach(() => { inlineDiffs = false; inlineShell = false })

globalThis.window = { addEventListener: () => {}, matchMedia: () => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} }) }
globalThis.localStorage = { getItem: () => null, setItem: () => {}, removeItem: () => {} }

mock.module('@/lib/appearance', () => ({
  useEffectsEnabled: () => false,
  useInlineDiffs: () => inlineDiffs,
  useInlineShellCommands: () => inlineShell,
}))
// Same shape as ActivityBlock.test.mjs: bun's module mocks are process-wide.
mock.module('./EditDiffBlock', () => ({
  hasInlineDiff: (call) => (call.content ?? []).some(
    (block) => block.type === 'diff' && block.old_text !== block.new_text,
  ),
  EditDiffBlock: ({ call }) => createElement(
    'span',
    null,
    call.content?.find((block) => block.type === 'diff')?.new_text,
  ),
}))

const { ToolDisclosure } = await import('./ToolDisclosure')
const render = (props) => renderToStaticMarkup(createElement(ToolDisclosure, props))

const read = { id: 'r1', tool_name: 'Read', status: 'completed', raw_input: { file_path: '/a/b.ts' }, raw_output: 'contents' }

test('collapsed row shows verb, target and one-line result, not the raw body', () => {
  const html = render({ calls: [read] })
  expect(html).toContain('Read')
  expect(html).toContain('/a/b.ts')
  expect(html).toContain('contents')
  expect(html).not.toContain('file_path')
})

test('verbose expands the body directly, with no second click', () => {
  const html = render({ calls: [read], verbose: true })
  expect(html).toContain('file_path')
  expect(html).toContain('aria-expanded="true"')
})

test('find-in-page expands rows', () => {
  expect(render({ calls: [read], findActive: true })).toContain('file_path')
})

test('inline diff and shell blocks render without a click when the settings are on', () => {
  const edit = { id: 'e1', tool_name: 'Edit', content: [{ type: 'diff', old_text: 'a', new_text: 'head\nDIFF-NEW' }] }
  const bash = { id: 'b1', tool_name: 'Bash', raw_input: { command: 'ls' }, raw_output: 'first\nSHELL-OUT' }
  expect(render({ calls: [edit] })).not.toContain('DIFF-NEW')
  expect(render({ calls: [bash] })).not.toContain('SHELL-OUT')
  inlineDiffs = true
  expect(render({ calls: [edit] })).toContain('DIFF-NEW')
  inlineShell = true
  expect(render({ calls: [bash] })).toContain('SHELL-OUT')
})

test('a row with only a title or status is not expandable', () => {
  const html = render({ calls: [{ id: 't', tool_name: 'Read', title: 'Read x', status: 'completed' }] })
  expect(html).toContain('disabled')
  expect(html).not.toContain('aria-expanded')
})

test('status is available to screen readers and duplicate ids get distinct keys', () => {
  const failed = { ...read, status: 'failed' }
  expect(render({ calls: [failed] })).toContain('Failed: ')
  expect(() => render({ calls: [read, read] })).not.toThrow()
})
