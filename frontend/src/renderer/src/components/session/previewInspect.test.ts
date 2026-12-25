// bun:test has no types in this project; run with `bun test`.
// @ts-expect-error untyped module
import { describe, expect, test } from 'bun:test'
import {
  INSPECT_PREFIX,
  buildInspectScript,
  clampDescriptor,
  parseDebugSource,
  parseInspectMessage,
  projectIdForPath,
  sanitizeDataSource,
} from './previewInspectScript'

describe('clampDescriptor', () => {
  test('enforces backend limits', () => {
    const d = clampDescriptor({
      tag: 'X'.repeat(50),
      id: 'i'.repeat(150),
      classes: Array.from({ length: 30 }, () => 'c'.repeat(150)),
      text: `  a\n  b ${'z'.repeat(300)}`,
      dataSource: 'src/App.tsx:3',
    })
    expect(d.tag).toHaveLength(32)
    expect(d.id).toHaveLength(100)
    expect(d.classes).toHaveLength(20)
    expect(d.classes[0]).toHaveLength(100)
    expect(d.text.length).toBe(200)
    expect(d.text.startsWith('a b z')).toBe(true)
    expect(d.dataSource).toBe('src/App.tsx:3')
  })
  test('tolerates garbage and omits empty dataSource', () => {
    expect(clampDescriptor(null)).toEqual({ tag: '', id: '', classes: [], text: '' })
    expect(clampDescriptor({ classes: [1, '', 'ok'], dataSource: '' }).classes).toEqual(['ok'])
  })
})

describe('parseDebugSource', () => {
  test('formats file:line:col', () => {
    expect(parseDebugSource({ fileName: '/a/b.tsx', lineNumber: 12, columnNumber: 4 })).toBe('/a/b.tsx:12:4')
    expect(parseDebugSource({ fileName: 'b.tsx', lineNumber: 12 })).toBe('b.tsx:12')
  })
  test('rejects invalid', () => {
    expect(parseDebugSource(undefined)).toBeUndefined()
    expect(parseDebugSource({ fileName: 'b.tsx', lineNumber: 0 })).toBeUndefined()
    expect(parseDebugSource({ lineNumber: 3 })).toBeUndefined()
  })
})

describe('parseInspectMessage', () => {
  const head = `${INSPECT_PREFIX}abc:`
  test('parses pick and cancel', () => {
    expect(parseInspectMessage(`${head}${JSON.stringify({ cancel: true })}`, 'abc')).toEqual({ kind: 'cancel' })
    const m = parseInspectMessage(`${head}${JSON.stringify({ descriptor: { tag: 'DIV', id: 'x' } })}`, 'abc')
    expect(m).toEqual({ kind: 'pick', descriptor: { tag: 'div', id: 'x', classes: [], text: '' } })
  })
  test('ignores wrong nonce, other logs, bad json', () => {
    expect(parseInspectMessage(`${head}{}`, 'zzz')).toBeNull()
    expect(parseInspectMessage('hello', 'abc')).toBeNull()
    expect(parseInspectMessage(`${head}{nope`, 'abc')).toBeNull()
    expect(parseInspectMessage(`${head}{"cancel":true}`, '')).toBeNull()
  })
})

describe('buildInspectScript', () => {
  test('is syntactically valid and embeds nonce', () => {
    const s = buildInspectScript('abc')
    expect(() => new Function(s)).not.toThrow()
    expect(s).toContain(`${INSPECT_PREFIX}abc:`)
    expect(s).toContain('di.inspect.stop')
  })
})

describe('projectIdForPath', () => {
  const projects = [
    { id: 'a', local_folders: [{ path: '/w/app/' }] },
    { id: 'b', local_folders: [{ path: '/w/app/sub' }] },
  ]
  test('matches exact, nested and prefers the longest folder', () => {
    expect(projectIdForPath(projects, '/w/app')).toBe('a')
    expect(projectIdForPath(projects, '/w/app/x/y')).toBe('a')
    expect(projectIdForPath(projects, '/w/app/sub/z')).toBe('b')
  })
  test('no match returns undefined', () => {
    expect(projectIdForPath(projects, '/w/application')).toBeUndefined()
    expect(projectIdForPath(undefined, '/w')).toBeUndefined()
    expect(projectIdForPath(projects, undefined)).toBeUndefined()
  })
})

describe('hardening', () => {
  test('sanitizeDataSource rejects unsafe values', () => {
    expect(sanitizeDataSource('src/App.tsx:3:4')).toBe('src/App.tsx:3:4')
    expect(sanitizeDataSource('@/a+b/x-y.tsx:1')).toBe('@/a+b/x-y.tsx:1')
    for (const bad of ['../x.ts:1', 'a/../b.ts:1', '/a/../x.ts:1', '//host/share/x.ts:1', 'C:x.ts:1', 'C:/../x.ts:1', 'a\\b.ts:1', 'a\0b.ts:1', 'a.ts', 'a.ts:1:2:3', 'a b.ts:1', '..:1']) {
      expect(sanitizeDataSource(bad)).toBe('')
    }
    expect(sanitizeDataSource('/Users/me/app/src/App.tsx:3:4')).toBe('/Users/me/app/src/App.tsx:3:4')
    expect(sanitizeDataSource('C:/Work/App/x.ts:1')).toBe('C:/Work/App/x.ts:1')
    expect(sanitizeDataSource(`/${'a'.repeat(600)}.ts:1`)).toBe('')
    expect(clampDescriptor({ tag: 'a', dataSource: '/abs/x.ts:1' }).dataSource).toBe('/abs/x.ts:1')
  })
  test('oversized and non-object messages are rejected', () => {
    const head = `${INSPECT_PREFIX}abc:`
    expect(parseInspectMessage(`${head}${JSON.stringify({ descriptor: { text: 'x'.repeat(5000) } })}`, 'abc')).toBeNull()
    expect(parseInspectMessage(`${head}[1]`, 'abc')).toBeNull()
    expect(parseInspectMessage(`${head}{"descriptor":[1]}`, 'abc')).toBeNull()
  })
  test('classes are sliced before filtering', () => {
    const classes = [...Array.from({ length: 20 }, () => 1), 'late']
    expect(clampDescriptor({ classes }).classes).toEqual([])
  })
  test('script uses a private Symbol slot, never window', () => {
    const s = buildInspectScript('abc')
    expect(s).not.toContain('window.__diInspectStop')
    expect(s).toContain('Symbol.for')
    expect(s).toContain('isTrusted')
    expect(s).toContain('focusin')
  })
})

describe('projectIdForPath hardening', () => {
  test('normalises backslashes, dot segments and case', () => {
    const projects = [{ id: 'a', local_folders: [{ path: 'C:\\Work\\App' }] }]
    expect(projectIdForPath(projects, 'c:/work/app/./src/../lib', true)).toBe('a')
    expect(projectIdForPath(projects, 'c:/work/app/x', false)).toBeUndefined()
    expect(projectIdForPath([{ id: 'a', local_folders: [{ path: '/w/app' }] }], '/w/app/../other')).toBeUndefined()
  })
  test('ties between projects are ambiguous; best of several paths wins', () => {
    const tie = [
      { id: 'a', local_folders: [{ path: '/w/app' }] },
      { id: 'b', local_folders: [{ path: '/w/app' }] },
    ]
    expect(projectIdForPath(tie, '/w/app/x', false)).toBeUndefined()
    const nested = [
      { id: 'a', local_folders: [{ path: '/w' }] },
      { id: 'b', local_folders: [{ path: '/w/app' }] },
    ]
    expect(projectIdForPath(nested, ['/w/x', '/w/app/y'], false)).toBe('b')
    expect(projectIdForPath(nested, [undefined, '/w/x'], false)).toBe('a')
  })
})
