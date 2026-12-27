/* global console, performance */
// How much a streaming reply costs. Run from frontend/:
//   bun test ./scripts/markdown-stream.bench.mjs
import { test } from 'bun:test'
import { draws, mountMessage } from '../src/renderer/src/components/session/fixtures/markdownHarness.mjs'

const PIECE = 1000
const TAIL_PIECE = 40
const TAIL_UPDATES = 20

function section(n) {
  return [
    `## Step ${n}`,
    '',
    `This paragraph explains step ${n} with **bold**, \`inline code\`, and a [link](https://example.com/${n}).`,
    'It continues on a second line so that the block has some body to parse.',
    '',
    `- first item of ${n}`,
    '- second item with `code`',
    '',
    '- third item after a blank line',
    '',
    '| name | value |',
    '| --- | --- |',
    `| alpha | ${n} |`,
    `| beta | ${n * 2} |`,
    '',
    '```ts',
    ...Array.from({ length: 24 }, (_, line) => `const value${line} = compute(${n}, ${line})`),
    '```',
    '',
  ]
}

function reply() {
  const lines = []
  for (let n = 1; lines.length < 4940; n++) lines.push(...section(n))
  lines.length = 4940
  lines.push('', '```ts')
  while (lines.length < 5000) lines.push(`const open${lines.length} = true`)
  return lines.join('\n')
}

test('stream a 5,000-line reply', async () => {
  const text = reply()
  const message = await mountMessage()
  const lengths = []
  for (let end = PIECE; end < text.length - TAIL_PIECE * TAIL_UPDATES; end += PIECE) lengths.push(end)
  const tail = Array.from({ length: TAIL_UPDATES }, (_, i) => text.length - TAIL_PIECE * (TAIL_UPDATES - 1 - i))
  const run = (ends) => ends.map((end) => {
    draws.length = 0
    const start = performance.now()
    message.show(text.slice(0, end))
    return { ms: performance.now() - start, draws: draws.length, chars: draws.reduce((a, b) => a + b, 0) }
  })
  const body = run(lengths)
  const last = run(tail)
  const all = [...body, ...last]
  const mean = (rows, key) => rows.reduce((sum, row) => sum + row[key], 0) / rows.length
  console.log(JSON.stringify({
    lines: text.split('\n').length,
    chars: text.length,
    updates: all.length,
    totalMs: Math.round(all.reduce((sum, row) => sum + row.ms, 0)),
    slowestMs: Math.round(Math.max(...all.map((row) => row.ms))),
    tail: {
      meanMs: +mean(last, 'ms').toFixed(1),
      blocksDrawnPerUpdate: +mean(last, 'draws').toFixed(2),
      charsParsedByRenderPerUpdate: Math.round(mean(last, 'chars')),
    },
  }))
  message.unmount()
}, 600000)
