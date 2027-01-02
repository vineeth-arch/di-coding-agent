import { fileURLToPath } from 'node:url'
import { createRequire } from 'node:module'
import { expect, test } from 'bun:test'
import { build } from 'bun'
import * as React from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

const require = createRequire(import.meta.url)
const bundle = await build({
  entrypoints: [fileURLToPath(new URL('./BackendBanner.tsx', import.meta.url))],
  target: 'browser',
  format: 'cjs',
  tsconfig: fileURLToPath(new URL('../../../../../tsconfig.json', import.meta.url)),
  external: ['react', 'react/jsx-runtime', 'react/jsx-dev-runtime', 'react-dom', 'lucide-react', 'motion/react'],
  define: { 'import.meta.env': '{}' },
})
if (!bundle.success) throw new AggregateError(bundle.logs)
const mod = { exports: {} }
new Function('require', 'module', 'exports', await bundle.outputs[0].text())(require, mod, mod.exports)

const local = 'http://127.0.0.1:5399'
const banner = (connection, props) => renderToStaticMarkup(React.createElement(mod.exports.BackendBanner, {
  connection: { status: 'connected', url: local, backend: null, ...connection },
  onRetry() {},
  ...props,
}))

test('a lost or restarting backend is a quiet status line', () => {
  for (const connection of [{ status: 'reconnecting' }, { status: 'reconnecting', backend: { state: 'restarting' } }]) {
    expect(banner(connection)).toContain('role="status"')
    expect(banner(connection)).toContain('Reconnecting…')
    expect(banner(connection)).not.toContain('<button')
  }
  expect(banner({})).not.toContain('Reconnecting')
})

test('a failed backend says why and offers retry, plus logs where the shell has them', () => {
  const failed = { status: 'reconnecting', backend: { state: 'failed', reason: 'Port 5399 is already in use.' } }
  const html = banner(failed, { onOpenLogs() {} })
  expect(html).toContain('role="alert"')
  expect(html).toContain('Port 5399 is already in use.')
  expect(html).toContain('Retry')
  expect(html).toContain('Open logs')
  expect(banner(failed)).not.toContain('Open logs')
  expect(banner({ ...failed, status: 'connected', url: 'https://remote.example' })).not.toContain('Port 5399')
})
