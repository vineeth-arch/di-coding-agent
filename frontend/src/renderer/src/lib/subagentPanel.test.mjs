import { fileURLToPath } from 'node:url'
import { expect, test } from 'bun:test'
import { build } from 'bun'

async function loadModule(relativePath) {
  const bundle = await build({
    entrypoints: [fileURLToPath(new URL(relativePath, import.meta.url))],
    target: 'browser',
    format: 'cjs',
    define: { 'import.meta.env': '{}' },
  })
  if (!bundle.success) throw new AggregateError(bundle.logs)
  const mod = { exports: {} }
  new Function('module', 'exports', await bundle.outputs[0].text())(mod, mod.exports)
  return mod.exports
}

const panel = await loadModule('./subagentPanel.ts')
const { mergeProviderSubagentView } = await loadModule('./providerSubagents.ts')

const sa = (id, f = {}) => ({ id, key: id, seq: 1, updated_at: '2026-01-01T00:00:00Z', ...f })

test('groups running vs finished', () => {
  const g = panel.groupSubagents([sa('a'), sa('b', { status: 'failed' }), sa('c', { status: 'completed' })])
  expect(g.running.map((s) => s.id)).toEqual(['a'])
  expect(g.finished.map((s) => s.id)).toEqual(['b', 'c'])
})

test('totals and progress', () => {
  const list = [sa('a', { steps: 3 }), sa('b', { steps: 9 }), sa('c')]
  expect(panel.totalSteps(list)).toBe(12)
  expect(panel.maxSteps(list)).toBe(9)
  expect(panel.progressFraction(3, 9)).toBeCloseTo(1 / 3)
  expect(panel.progressFraction(undefined, 9)).toBe(0)
  expect(panel.progressFraction(5, 0)).toBe(0)
})

test('formats elapsed', () => {
  expect(panel.formatElapsed(65_000)).toBe('1:05')
  expect(panel.formatElapsed(3_725_000)).toBe('1:02:05')
  expect(panel.formatElapsed(-5)).toBe('0:00')
})

test('wall clock', () => {
  const done = [sa('a', { status: 'completed', started_at_ms: 1000, completed_at_ms: 11000 }), sa('b', { status: 'completed', started_at_ms: 2000, completed_at_ms: 31000 })]
  expect(panel.wallClockMs(done, 99999)).toBe(30000)
  const live = [...done, sa('c', { started_at_ms: 5000 })]
  expect(panel.wallClockMs(live, 61000)).toBe(60000)
  expect(panel.wallClockMs([sa('x')], 1)).toBeNull()
})

test('avatar is deterministic, symmetric, non-empty', () => {
  const a = panel.avatarPixels('agent-1')
  expect(a).toEqual(panel.avatarPixels('agent-1'))
  expect(a.length).toBe(5)
  for (const row of a) {
    expect(row.length).toBe(5)
    expect(row[0]).toBe(row[4])
    expect(row[1]).toBe(row[3])
  }
  expect(a.flat().some(Boolean)).toBe(true)
  expect(panel.avatarColor('agent-1')).toBe(panel.avatarColor('agent-1'))
})

test('merge keeps steps and recent_steps when newer update omits them', () => {
  const prev = sa('a', { seq: 1, steps: 4, recent_steps: ['x', 'y'] })
  const next = sa('a', { seq: 2, status: 'completed' })
  const m = mergeProviderSubagentView(prev, next)
  expect(m.steps).toBe(4)
  expect(m.recent_steps).toEqual(['x', 'y'])
  expect(m.status).toBe('completed')
  const m2 = mergeProviderSubagentView(m, sa('a', { seq: 3, steps: 6, recent_steps: ['z'] }))
  expect(m2.steps).toBe(6)
  expect(m2.recent_steps).toEqual(['z'])
  const m3 = mergeProviderSubagentView(sa('a', { seq: 5, steps: 6, recent_steps: ['z'] }), sa('a', { seq: 2, steps: 1, recent_steps: ['old'] }))
  expect(m3.steps).toBe(6)
})
