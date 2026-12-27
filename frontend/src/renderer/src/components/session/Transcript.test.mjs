import { expect, test } from 'bun:test'
import { build, spawn } from 'bun'
import { mkdir, mkdtemp, rm } from 'node:fs/promises'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { electron } from '../../../../../scripts/test-electron.mjs'

test('a message that cannot be drawn shows an error in its place and leaves the others readable', async () => {
  const runs = fileURLToPath(new URL('../../../../../../runs/', import.meta.url))
  const fixtures = fileURLToPath(new URL('../../../../../scripts/fixtures/', import.meta.url))
  await mkdir(runs, { recursive: true })
  const output = await mkdtemp(join(runs, 'broken-message-'))
  try {
    const built = await build({
      entrypoints: [join(fixtures, 'broken-message-renderer.tsx')],
      target: 'browser',
      outdir: output,
      naming: { entry: 'renderer.[ext]', asset: '[name]-[hash].[ext]' },
      define: { 'import.meta.env': '{}', 'import.meta.url': '"http://127.0.0.1/"' },
      plugins: [{
        name: 'vite-assets',
        setup(builder) {
          builder.onResolve({ filter: /\?(raw|url)$/ }, ({ path }) => ({ path, namespace: 'asset' }))
          builder.onLoad({ filter: /.*/, namespace: 'asset' }, () => ({ contents: 'export default ""', loader: 'js' }))
        },
      }],
    })
    expect(built.logs).toEqual([])
    const child = spawn([electron, join(fixtures, 'offscreen-main.mjs'), output], {
      env: { ...process.env, TMPDIR: output },
      stdout: 'pipe',
      stderr: 'pipe',
    })
    const [code, stdout, stderr] = await Promise.all([child.exited, new Response(child.stdout).text(), new Response(child.stderr).text()])
    expect({ code, error: code ? stdout + stderr : '' }).toEqual({ code: 0, error: '' })
    expect(JSON.parse(stdout)).toEqual({ seen: false, result: { first: true, last: true, errors: 1 } })
  } finally {
    await rm(output, { recursive: true, force: true })
  }
}, 30_000)
