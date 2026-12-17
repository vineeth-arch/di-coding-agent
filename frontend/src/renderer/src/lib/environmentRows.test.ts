// bun:test has no types in this project (other tests are .mjs); run with `bun test`.
// @ts-expect-error untyped module
import { describe, expect, test } from 'bun:test'
import { environmentRows } from './environmentRows'

const labels = (input: Parameters<typeof environmentRows>[0]) => environmentRows(input).rows.map((row) => row.kind)

describe('environmentRows', () => {
  test('empty cwd yields no local rows', () => {
    expect(labels({})).toEqual([])
    expect(labels({ cwd: '', branch: 'main' })).toEqual([])
  })

  test('cloud sessions skip folders, git and instructions', () => {
    const model = environmentRows({ cloud: true, cwd: '/a/b', branch: 'main', changes: [{ added: 3, deleted: 1 }], contextFiles: [{ path: '/m/MEMORY.md', source: 'memory' }] })
    expect(model.rows.map((row) => row.kind)).toEqual(['memory'])
    expect(model.changes).toBeNull()
  })

  test('no git hides branch and changes', () => {
    const model = environmentRows({ cwd: '/work/app', changes: [{ added: 2, deleted: 0 }] })
    expect(model.rows.map((row) => row.kind)).toEqual(['folder', 'instructions'])
    expect(model.changes).toBeNull()
  })

  test('folder uses basename with full path title and additional dirs follow', () => {
    const { rows } = environmentRows({ cwd: '/work/app', additionalDirectories: [{ cwd: '/work/lib' }, { cwd: 'C:\\x\\shared' }] })
    expect(rows.slice(0, 3)).toMatchObject([
      { label: 'app', title: '/work/app' },
      { label: 'lib', title: '/work/lib' },
      { label: 'shared', title: 'C:\\x\\shared' },
    ])
  })

  test('instructions shows basename when present, None otherwise', () => {
    const present = environmentRows({ cwd: '/w', contextFiles: [{ path: '/w/CLAUDE.md', source: 'project' }] }).rows
    expect(present.find((row) => row.kind === 'instructions')).toMatchObject({ hint: 'CLAUDE.md' })
    const absent = environmentRows({ cwd: '/w', contextFiles: [{ path: '/home/CLAUDE.md', source: 'user' }] }).rows
    expect(absent.find((row) => row.kind === 'instructions')).toMatchObject({ hint: 'None' })
  })

  test('memory present or absent', () => {
    expect(labels({ cwd: '/w', contextFiles: [{ path: '/m/MEMORY.md', source: 'memory' }] })).toContain('memory')
    expect(labels({ cwd: '/w', contextFiles: [] })).not.toContain('memory')
  })

  test('connectors summary', () => {
    expect(environmentRows({ servers: [{ status: 'connected' }, { status: 'disabled' }] }).connectors).toEqual({ reconnect: 0, summary: 'All connected' })
    expect(environmentRows({ servers: [{ status: 'needs_auth' }, { status: 'auth_error' }, { status: 'connected' }] }).connectors).toEqual({ reconnect: 2, summary: '2 to reconnect' })
    expect(environmentRows({}).connectors).toBeNull()
  })

  test('changes sum and hide at zero', () => {
    const base = { cwd: '/w', branch: 'main' }
    expect(environmentRows({ ...base, changes: [{ added: 3, deleted: 1 }, { added: 2, deleted: 4 }] }).changes).toEqual({ added: 5, deleted: 5 })
    expect(environmentRows({ ...base, changes: [] }).changes).toBeNull()
  })

  test('outputs cap at 6 with remainder', () => {
    const outputs = Array.from({ length: 9 }, (_, i) => ({ id: `${i}`, label: `f${i}` }))
    const model = environmentRows({ outputs })
    expect(model.outputs.items).toHaveLength(6)
    expect(model.outputs.more).toBe(3)
  })
})
