import { expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import {
  backgroundLabel, backgroundTasks, compactTokens, compactionLabel, contextPercent, durationLabel,
  isVerboseTranscript, modeLabel, stripAnsi, toolRowSummary,
} from './toolPresentation'

// Values come from the recorded Claude Code fixture, not hand-typed.
function fixtureCompaction() {
  const file = join(__dirname, '../../../../../../backend/internal/acp/testdata/claude-parity/compact.jsonl')
  for (const line of readFileSync(file, 'utf8').split('\n')) {
    const c = line.includes('"preTokens"') && JSON.parse(line).update?._meta?.jetbrains?.air?.contextCompaction
    if (c?.preTokens) return { pre_tokens: c.preTokens, post_tokens: c.postTokens }
  }
  throw new Error('no compaction in fixture')
}

test('compaction label from recorded fixture', () => {
  expect(compactionLabel(fixtureCompaction())).toBe('Conversation compacted · 32.9k → 19.1k tokens')
})
test('compaction label degrades', () => {
  expect(compactionLabel(undefined)).toBe('Conversation compacted')
  expect(compactionLabel({ pre_tokens: 5000 })).toBe('Conversation compacted · 5k tokens')
})
test('compactTokens', () => {
  expect(compactTokens(999)).toBe('999')
  expect(compactTokens(1_250_000)).toBe('1.2M')
})
test('background label', () => {
  const call = { id: 'a', status: 'in_progress', runtime: { background: true } }
  expect(backgroundLabel(call)).toBe('running in background')
  expect(backgroundLabel({ ...call, status: 'completed' })).toBe('ran in background')
  expect(backgroundLabel({ id: 'b', status: 'in_progress' })).toBe('')
})
test('row summary: verb, target, duration, one-line result', () => {
  const row = toolRowSummary({
    id: 'x', tool_name: 'Bash', status: 'completed', raw_input: { command: 'go test ./...' },
    raw_output: '\u001b[32mok\u001b[0m pkg 0.2s\nmore', runtime: { elapsed_time_seconds: 2.34 },
  })
  expect(row).toMatchObject({ verb: 'Ran', target: 'go test ./...', status: 'done', duration: '2.3s', result: 'ok pkg 0.2s' })
  expect(toolRowSummary({ id: 'y', tool_name: 'Read', status: 'running', raw_input: { file_path: '/a/b.ts' } })).toMatchObject({ verb: 'Reading', status: 'running', result: '' })
  expect(toolRowSummary({ id: 'z', tool_name: 'Edit', status: 'failed' }).status).toBe('failed')
})
test('background tasks tail output', () => {
  const tasks = backgroundTasks([
    { id: '1', tool_name: 'Bash', status: 'running', raw_input: { command: 'npm run dev' }, raw_output: 'a\nb\nc\nd', runtime: { background: true } },
    { id: '2', tool_name: 'Bash', status: 'completed' },
  ])
  expect(tasks).toEqual([{ id: '1', label: 'npm run dev', status: 'running', outputTail: 'b\nc\nd' }])
})
test('stripAnsi, duration, context, mode, verbose', () => {
  expect(stripAnsi('\u001b[1;31mred\u001b[0m \u001b]0;title\u0007x')).toBe('red x')
  expect(durationLabel(75)).toBe('1m 15s')
  expect(contextPercent(50_000, 200_000)).toBe(25)
  expect(contextPercent(1, null)).toBeNull()
  expect(modeLabel('acceptEdits')).toBe('Accept Edits')
  expect(isVerboseTranscript({ verboseTranscript: true })).toBe(true)
  expect(isVerboseTranscript(undefined)).toBe(false)
})

import { hasExpandableToolDetail as hasToolCallDetail } from './toolPresentation'

test('durationLabel rounds total seconds before splitting', () => {
  expect(durationLabel(59.6)).toBe('1m 0s')
  expect(durationLabel(119.6)).toBe('2m 0s')
  expect(durationLabel(9.96)).toBe('10s')
  expect(durationLabel(61)).toBe('1m 1s')
})
test('stripAnsi handles 8-bit CSI, string sequences and carriage returns', () => {
  expect(stripAnsi('\u009b31mred\u009b0m')).toBe('red')
  expect(stripAnsi('a\u001bPsecret payload\u001b\\b')).toBe('ab')
  expect(stripAnsi('a\u001b_apc data\u001b\\b\u001b^pm\u001b\\c')).toBe('abc')
  expect(stripAnsi('a\u001b]0;never ended\nnext')).toBe('a\nnext')
  expect(stripAnsi('a\u001bPunterminated')).toBe('a')
  expect(stripAnsi('10%\r50%\r100%\nnext\r\nlast')).toBe('100%\nnext\nlast')
})
test('hasToolCallDetail needs input, output or a diff, not title/status', () => {
  expect(hasToolCallDetail({ id: '1', title: 't', tool_name: 'Read', status: 'completed' })).toBe(false)
  expect(hasToolCallDetail({ id: '1', raw_input: {} })).toBe(false)
  expect(hasToolCallDetail({ id: '1', raw_input: { a: 1 } })).toBe(true)
  expect(hasToolCallDetail({ id: '1', raw_output: 'x' })).toBe(true)
  expect(hasToolCallDetail({ id: '1', raw_output: '  ' })).toBe(false)
  expect(hasToolCallDetail({ id: '1', content: [{ type: 'diff', old_text: 'a', new_text: 'b' }] })).toBe(true)
})
test('summary only reads the head of huge output; background tail the end', () => {
  const big = 'first line\n' + 'x'.repeat(1_000_000)
  expect(toolRowSummary({ id: '1', tool_name: 'Bash', status: 'completed', raw_output: big }).result).toBe('first line')
  const long = 'head\n' + 'y'.repeat(10_000) + '\nlast line'
  const [task] = backgroundTasks([{ id: '1', tool_name: 'Bash', status: 'running', raw_output: long, runtime: { background: true } }])
  expect(task.outputTail.endsWith('last line')).toBe(true)
  expect(task.outputTail.length).toBeLessThanOrEqual(4096)
})
test('contextPercent clamps to 0..100', () => {
  expect(contextPercent(-5, 100)).toBe(0)
  expect(contextPercent(500, 100)).toBe(100)
})
