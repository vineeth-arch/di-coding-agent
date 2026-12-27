import { expect, test } from 'bun:test'
import { commentsByFile, formatComments, placeComment, selectLines } from './comments'
import { parseUnifiedDiff } from './parseUnifiedDiff'

// A new-file diff of the given lines, so line numbers are 1..n.
const added = (lines) => parseUnifiedDiff(`@@ -0,0 +1,${lines.length} @@\n${lines.map((line) => `+${line}`).join('\n')}\n`)
const comment = (lines, start, side = 'new') => ({ id: 'c', path: 'a.ts', side, start, end: start + lines.length - 1, lines, body: 'why?' })
const at = (hunks, value) => placeComment(hunks, value)?.start ?? 'outdated'

test('a comment follows its lines when lines are added above', () => {
  expect(at(added(['one', 'two', 'x', 'y', 'target']), comment(['target'], 3))).toBe(5)
  expect(placeComment(added(['new', 'a', 'b']), comment(['a', 'b'], 1))).toEqual({ row: 2, start: 2, end: 3 })
})

test('an edited or removed line is outdated', () => {
  expect(at(added(['one', 'targets', 'three']), comment(['target'], 2))).toBe('outdated')
  expect(at(added(['a', 'other']), comment(['a', 'b'], 1))).toBe('outdated')
  expect(at([], comment(['a'], 1))).toBe('outdated')
})

test('repeated text takes the nearest place, and two equally near places are outdated', () => {
  const hunks = added(['}', 'a', '}', 'b', 'c', 'd', '}'])
  expect(at(hunks, comment(['}'], 6))).toBe(7)
  expect(at(hunks, comment(['}'], 3))).toBe(3)
  expect(at(hunks, comment(['}'], 2))).toBe('outdated')
  expect(at(hunks, comment(['}'], 5))).toBe('outdated')
})

test('lines are matched only on their own side, without crossing collapsed lines', () => {
  const hunks = parseUnifiedDiff('@@ -4,3 +4,3 @@\n keep\n-gone\n+here\n last\n@@ -20,1 +20,1 @@\n next\n')
  expect(at(hunks, comment(['gone'], 5, 'old'))).toBe(5)
  expect(at(hunks, comment(['gone'], 5))).toBe('outdated')
  expect(at(hunks, comment(['here'], 5, 'old'))).toBe('outdated')
  expect(at(hunks, comment(['last', 'next'], 6))).toBe('outdated')
})

test('the last line and CRLF files still match', () => {
  expect(at(added(['a', 'end']), comment(['end'], 2))).toBe(2)
  expect(at(added(['a\r', 'b\r']), comment(['b'], 2))).toBe(2)
  expect(selectLines(added(['a\r']), 0, 0).lines).toEqual(['a'])
})

test('the cut last line of a truncated diff takes no comment', () => {
  const hunks = parseUnifiedDiff('@@ -0,0 +1,9 @@\n+whole\n+cu')
  expect(selectLines(hunks, 1, 1, true)).toBeNull()
  expect(selectLines(hunks, 0, 1, true).lines).toEqual(['whole'])
  expect(at(hunks, comment(['cu'], 2))).toBe(2)
  expect(placeComment(hunks, comment(['cu'], 2), true)).toBeNull()
})

test('a selection is one side of one hunk, at most 50 lines', () => {
  const hunks = parseUnifiedDiff('@@ -1,3 +1,3 @@\n a\n-b\n+B\n c\n@@ -9,1 +9,1 @@\n z\n')
  expect(selectLines(hunks, 1, 0)).toMatchObject({ side: 'old', start: 1, end: 2, lines: ['a', 'b'] })
  expect(selectLines(hunks, 0, 3)).toMatchObject({ side: 'new', start: 1, end: 3, lines: ['a', 'B', 'c'] })
  expect(selectLines(hunks, 2, 4)).toMatchObject({ side: 'new', start: 2, end: 3, rows: [2, 3] })
  const long = added(Array.from({ length: 80 }, (_, index) => `l${index + 1}`))
  expect(selectLines(long, 0, 79)).toMatchObject({ start: 1, end: 50 })
  expect(selectLines(long, 79, 0)).toMatchObject({ start: 31, end: 80 })
})

test('comments go to their file, follow a rename, and are left over when the file is gone', () => {
  const on = (path) => ({ ...comment(['x'], 1), id: path, path })
  const files = [{ path: 'new.ts', old_path: 'old.ts', status: 'renamed' }, { path: 'a.ts', status: 'modified' }]
  const { byFile, gone } = commentsByFile(files, [on('old.ts'), on('a.ts'), on('deleted-again.ts')])
  expect(byFile.get(files[0]).map((c) => c.id)).toEqual(['old.ts'])
  expect(byFile.get(files[1]).map((c) => c.id)).toEqual(['a.ts'])
  expect(gone.map((c) => c.id)).toEqual(['deleted-again.ts'])
})

test('the message names each place, fences the lines past any fence inside, and says what is outdated', () => {
  const text = formatComments([
    { comment: comment(['x'], 3), path: 'a.ts', start: 3, end: 3 },
    { comment: { ...comment(['```js', '````'], 8, 'old'), body: 'drop' }, path: 'b.md', start: 8, end: 9, outdated: true },
  ])
  expect(text).toBe('a.ts:3\n```\nx\n```\nwhy?\n\nb.md:8-9 (old side, outdated: these lines are no longer in the diff)\n`````\n```js\n````\n`````\ndrop')
})
