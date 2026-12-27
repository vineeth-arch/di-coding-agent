import { fileURLToPath } from 'node:url'
import { createRequire } from 'node:module'
import { expect, test } from 'bun:test'
import { build } from 'bun'
import * as React from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

const require = createRequire(import.meta.url)
const bundle = await build({
  entrypoints: [fileURLToPath(new URL('./ErrorScreen.tsx', import.meta.url))],
  target: 'browser',
  format: 'cjs',
  tsconfig: fileURLToPath(new URL('../../../../../tsconfig.json', import.meta.url)),
  external: ['react', 'react/jsx-runtime', 'react/jsx-dev-runtime', 'react-dom', 'lucide-react', 'motion/react', '@tanstack/react-router'],
  define: { 'import.meta.env': '{}' },
})
if (!bundle.success) throw new AggregateError(bundle.logs)
const mod = { exports: {} }
new Function('require', 'module', 'exports', await bundle.outputs[0].text())(require, mod, mod.exports)
const { ErrorBoundary, errorDetails } = mod.exports

// Server rendering does not run boundaries, so drive React's two hooks directly.
function boundary(props) {
  const instance = new ErrorBoundary({ children: 'the content', ...props })
  instance.setState = (next) => { instance.state = { ...instance.state, ...next } }
  return {
    fail: (error) => { instance.state = ErrorBoundary.getDerivedStateFromError(error) },
    navigate: (resetKey) => {
      const previous = instance.props
      instance.props = { ...previous, resetKey }
      instance.componentDidUpdate(previous)
    },
    html: () => renderToStaticMarkup(React.createElement(React.Fragment, null, instance.render())),
  }
}

test.each([
  ['app', 'Design Insaeit Agent could not show this window.', ['Reload']],
  ['route', 'This page could not be shown.', ['Retry', 'Reload']],
  ['card', 'This message could not be shown.', ['Retry']],
])('a %s failure says what happened and offers a way on', (level, message, actions) => {
  const view = boundary({ level })
  expect(view.html()).toBe('the content')
  view.fail(new Error('boom'))
  const html = view.html()
  expect(html).toContain('role="alert"')
  expect(html).toContain(message)
  expect([...html.matchAll(/<button[^>]*>([^<]+)<\/button>/g)].map((match) => match[1])).toEqual([...actions, 'Copy details'])
  expect(html).not.toContain('Jaz')
})

test('navigating away clears the error screen', () => {
  const view = boundary({ level: 'card', resetKey: '/a' })
  view.fail(new Error('boom'))
  view.navigate('/a')
  expect(view.html()).toContain('role="alert"')
  view.navigate('/b')
  expect(view.html()).toBe('the content')
})

test('copied details carry the error and its stack, whatever was thrown', () => {
  const error = new TypeError('boom')
  expect(errorDetails(error)).toContain('TypeError: boom')
  expect(errorDetails(error)).toContain('ErrorScreen.test')
  expect(errorDetails('plain string')).toBe('plain string')
})
