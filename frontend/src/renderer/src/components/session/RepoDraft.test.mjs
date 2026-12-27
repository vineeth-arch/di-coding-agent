import { expect, test } from 'bun:test'
import { build, resolveSync, spawn } from 'bun'
import { mkdir, mkdtemp, rm } from 'node:fs/promises'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { electron } from '../../../../../scripts/test-electron.mjs'

test('drafts fill only empty fields, can be cancelled or refused, and nothing happens until the person acts', async () => {
  const runs = fileURLToPath(new URL('../../../../../../runs/', import.meta.url))
  const fixtures = fileURLToPath(new URL('../../../../../scripts/fixtures/', import.meta.url))
  await mkdir(runs, { recursive: true })
  const output = await mkdtemp(join(runs, 'drafts-'))
  try {
    const api = join(fixtures, 'repo-draft-api.ts')
    const source = fileURLToPath(new URL('../../', import.meta.url))
    const built = await build({
      entrypoints: [join(fixtures, 'repo-draft-renderer.tsx')],
      target: 'browser',
      outdir: output,
      naming: 'renderer.js',
      define: { 'import.meta.env': '{}' },
      plugins: [{
        name: 'backend-boundary',
        setup(builder) {
          // Resolves the `@/` alias itself: bun drops tsconfig paths here once a plugin takes part.
          builder.onResolve({ filter: /^@\// }, ({ path }) => ({
            path: /^@\/lib\/api\/(client|sessions)$/.test(path) ? api : resolveSync(`./${path.slice(2)}`, source),
          }))
        },
      }],
    })
    expect(built.logs).toEqual([])
    const child = spawn([electron, join(fixtures, 'offscreen-main.mjs'), output], { env: { ...process.env, TMPDIR: output }, stdout: 'pipe', stderr: 'pipe' })
    const [code, stdout, stderr] = await Promise.all([child.exited, new Response(child.stdout).text(), new Response(child.stderr).text()])
    expect({ code, error: code ? stdout + stderr : '' }).toEqual({ code: 0, error: '' })
    expect(JSON.parse(stdout).result).toEqual({
      closed: true,
      filled: 'Add greeting\n\nSays hello.',
      kept: 'my own words',
      offered: true,
      afterKeep: ['my own words', false],
      cancelled: ['my own words', true],
      refused: ['paid API is off for fake', 'my own words', false],
      replaced: 'Replacement',
      nothingDoneYet: true,
      opened: ['https://github.com/o/r/compare/main...feature/x?expand=1&title=Greet+%26+wave&body=Line+one%0ALine+two'],
      calls: [['aborted'], ['commit', 'Replacement'], ['push']],
      first: ['post', '/v1/threads/s1/committext', { kind: 'commit' }],
    })
  } finally {
    await rm(output, { recursive: true, force: true })
  }
}, 30_000)
