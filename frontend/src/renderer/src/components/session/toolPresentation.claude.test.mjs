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
