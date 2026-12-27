/* global URL */
// Renders one component with its collaborators stubbed and records every
// element it creates, so a test can press the control a person would.
import { fileURLToPath } from 'node:url'
import { build } from 'bun'
import { createRequire } from 'node:module'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

const require = createRequire(import.meta.url)
let elements = []

const record = (name) => {
  const runtime = require(name)
  const wrap = (fn) => fn && ((type, props, ...rest) => {
    elements.push({ type, props })
    return fn(type, props, ...rest)
  })
  return { ...runtime, jsx: wrap(runtime.jsx), jsxs: wrap(runtime.jsxs), jsxDEV: wrap(runtime.jsxDEV) }
}

export async function loadComponent(entry, stubs, base = import.meta.url, env = {}) {
  const bundle = await build({
    entrypoints: [fileURLToPath(new URL(entry, base))],
    target: 'browser',
    format: 'cjs',
    external: ['react', 'react/jsx-runtime', 'react/jsx-dev-runtime', 'react-dom', 'lucide-react', 'motion/react', ...Object.keys(stubs)],
    define: { 'import.meta.env': JSON.stringify(env) },
  })
  if (!bundle.success) throw new AggregateError(bundle.logs)
  const module = { exports: {} }
  new Function('require', 'module', 'exports', await bundle.outputs[0].text())(
    (name) => stubs[name] ?? (name.startsWith('react/jsx') ? record(name) : require(name)),
    module,
    module.exports,
  )
  return module.exports
}

export function render(component, props = {}) {
  elements = []
  const html = renderToStaticMarkup(createElement(component, props))
  const rendered = elements
  return {
    html,
    elements: rendered,
    // The props of the control with this accessible name.
    control(label) {
      const found = rendered.find((e) => e.props['aria-label'] === label)
      if (!found) throw new Error(`no control named ${label}`)
      return found.props
    },
  }
}
