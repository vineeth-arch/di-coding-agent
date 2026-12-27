import type { DiffHunk, DiffLine } from './parseUnifiedDiff'

export const MAX_COMMENT_LINES = 50

export type DiffSide = 'old' | 'new'

export interface LineRange {
  side: DiffSide
  start: number
  end: number
  lines: string[]
}

export interface DiffComment extends LineRange {
  id: string
  path: string
  body: string
}

// One rendered row, counted across hunks. The last row of a diff cut off
// mid-hunk may be half a line, so it is not offered.
interface Row {
  line: DiffLine
  hunk: number
  row: number
}

function diffRows(hunks: DiffHunk[], truncated?: boolean): Row[] {
  const rows = hunks.flatMap((hunk, index) => hunk.lines.map((line) => ({ line, hunk: index, row: 0 })))
  rows.forEach((row, index) => (row.row = index))
  const last = hunks.at(-1)
  if (truncated && last) {
    const count = (key: 'oldNo' | 'newNo') => last.lines.filter((line) => line[key] != null).length
    if (count('oldNo') < last.oldLines || count('newNo') < last.newLines) rows.pop()
  }
  return rows
}

const number = (line: DiffLine, side: DiffSide) => (side === 'old' ? line.oldNo : line.newNo)
const text = (line: DiffLine) => line.text.replace(/\r$/, '')

/** The lines a drag or Shift-click from one row to another stands for. */
export function selectLines(hunks: DiffHunk[], anchor: number, head: number, truncated?: boolean): (LineRange & { rows: [number, number] }) | null {
  const rows = diffRows(hunks, truncated)
  const from = rows[anchor]
  if (!from) return null
  const decides = from.line.kind === 'context' ? rows[head] ?? from : from
  const side: DiffSide = decides.line.kind === 'del' ? 'old' : 'new'
  const step = head < anchor ? -1 : 1
  const picked: Row[] = []
  for (let at = anchor; rows[at]?.hunk === from.hunk && (head - at) * step >= 0 && picked.length < MAX_COMMENT_LINES; at += step) {
    if (number(rows[at].line, side) != null) picked.push(rows[at])
  }
  if (!picked.length) return null
  if (step < 0) picked.reverse()
  const first = picked[0]
  const last = picked[picked.length - 1]
  return {
    side,
    start: number(first.line, side)!,
    end: number(last.line, side)!,
    lines: picked.map((row) => text(row.line)),
    rows: [first.row, last.row],
  }
}

/**
 * Finds a comment's lines again by their text, nearest to where they were.
 * Null when they are gone or two places are equally near.
 */
export function placeComment(hunks: DiffHunk[], comment: LineRange, truncated?: boolean): { row: number; start: number; end: number } | null {
  const rows = diffRows(hunks, truncated).filter((row) => number(row.line, comment.side) != null)
  let best: { row: number; start: number; end: number } | null = null
  let nearest = Infinity
  for (let at = 0; at + comment.lines.length <= rows.length; at++) {
    const start = number(rows[at].line, comment.side)!
    const matches = comment.lines.every(
      (line, offset) => number(rows[at + offset].line, comment.side) === start + offset && text(rows[at + offset].line) === line,
    )
    if (!matches) continue
    const distance = Math.abs(start - comment.start)
    if (distance > nearest) continue
    const end = start + comment.lines.length - 1
    best = distance === nearest ? null : { row: rows[at + comment.lines.length - 1].row, start, end }
    nearest = distance
  }
  return best
}

/** Which changed file each comment belongs to now; a renamed file keeps its comments. */
export function commentsByFile<File extends { path: string; old_path?: string }>(files: File[], comments: DiffComment[]) {
  const byFile = new Map<File, DiffComment[]>()
  const gone: DiffComment[] = []
  for (const comment of comments) {
    const file = files.find((item) => item.path === comment.path) ?? files.find((item) => item.old_path === comment.path)
    if (!file) gone.push(comment)
    else byFile.set(file, [...(byFile.get(file) ?? []), comment])
  }
  return { byFile, gone }
}

export interface SentComment {
  comment: DiffComment
  path: string
  start: number
  end: number
  outdated?: boolean
}

export function formatComments(comments: SentComment[]): string {
  return comments
    .map(({ comment, path, start, end, outdated }) => {
      const code = comment.lines.join('\n')
      const fence = '`'.repeat(Math.max(3, ...(code.match(/`+/g) ?? []).map((run) => run.length + 1)))
      const notes = [
        comment.side === 'old' ? 'old side' : '',
        outdated ? 'outdated: these lines are no longer in the diff' : '',
      ].filter(Boolean)
      const place = `${path}:${start}${end > start ? `-${end}` : ''}${notes.length ? ` (${notes.join(', ')})` : ''}`
      return `${place}\n${fence}\n${code}\n${fence}\n${comment.body}`
    })
    .join('\n\n')
}
