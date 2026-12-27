import { fileURLToPath } from 'node:url'
import { expect, test } from 'bun:test'
import { build } from 'bun'
import { createRequire } from 'node:module'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

const require = createRequire(import.meta.url)
const bundle = await build({
  entrypoints: [fileURLToPath(new URL('./ToolPermissionCard.tsx', import.meta.url))],
  target: 'browser',
  format: 'cjs',
  external: ['react', 'react/jsx-runtime', 'react/jsx-dev-runtime', 'lucide-react', '@/lib/api/sessions'],
})
if (!bundle.success) throw new AggregateError(bundle.logs)
const mod = { exports: {} }
new Function('module', 'exports', 'require', await bundle.outputs[0].text())(
  mod, mod.exports, (name) => (name === '@/lib/api/sessions' ? {} : require(name)))
const { ToolPermissionCard } = mod.exports

const event = (permission) => ({ session_id: 's', type: 'permission_request', permission })
const request = {
  id: 'p', status: 'pending', title: 'rm', tool_kind: 'execute', detail: 'rm -rf build\necho <done>',
  options: [{ id: 'once', name: 'Yes', kind: 'allow_once' }, { id: 'no', name: 'No', kind: 'reject_once' }],
}
const render = (permission) => renderToStaticMarkup(createElement(ToolPermissionCard, { event: event(permission) }))

test('a tool request shows the whole command with Allow and Deny', () => {
  const html = render(request)
  expect(html).toContain('rm -rf build\necho &lt;done&gt;')
  expect(html).toContain('aria-label="Command to allow or deny"')
  expect(html).toContain('tabindex="0"')
  expect(html).toContain('>Allow</button>')
  expect(html).toContain('>Deny</button>')
  expect(html).not.toContain('<textarea')
})

test('an answered request offers no buttons', () => {
  const html = render({ ...request, status: 'selected', selected_option_id: 'no' })
  expect(html).toContain('Denied')
  expect(html).not.toContain('<button')
})

test('a change is labelled as a change', () => {
  expect(render({ ...request, tool_kind: 'edit', detail: 'file_path: a.go' })).toContain('aria-label="Change to allow or deny"')
})
