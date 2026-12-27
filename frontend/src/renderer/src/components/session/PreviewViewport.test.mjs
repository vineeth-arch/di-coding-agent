import { expect, test } from 'bun:test'
import { build, spawn } from 'bun'
import { mkdir, mkdtemp, rm } from 'node:fs/promises'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { electron } from '../../../../../scripts/test-electron.mjs'

test('the preview lays out at the chosen size, scales to fit, keeps its page and remembers the choice', async () => {
  const runs = fileURLToPath(new URL('../../../../../../runs/', import.meta.url))
  const fixtures = fileURLToPath(new URL('../../../../../scripts/fixtures/', import.meta.url))
  await mkdir(runs, { recursive: true })
  const output = await mkdtemp(join(runs, 'viewport-'))
  try {
    const built = await build({ entrypoints: [join(fixtures, 'preview-viewport-renderer.tsx')], target: 'browser', outdir: output, naming: 'renderer.js', define: { 'import.meta.env': '{}' } })
    expect(built.logs).toEqual([])
    const child = spawn([electron, join(fixtures, 'offscreen-main.mjs'), output], { env: { ...process.env, TMPDIR: output }, stdout: 'pipe', stderr: 'pipe' })
    const [code, stdout, stderr] = await Promise.all([child.exited, new Response(child.stdout).text(), new Response(child.stderr).text()])
    expect({ code, error: code ? stdout + stderr : '' }).toEqual({ code: 0, error: '' })
    expect(JSON.parse(stdout).result).toEqual({
      full: { layout: [300, 500], query: 'phone', shown: [300, 500] },
      // 390 x 844 and 820 x 1180 scaled by the tighter side of a 300 x 500 panel.
      phone: { layout: [390, 844], query: 'phone', shown: [231, 500] },
      tablet: { layout: [820, 1180], query: 'tablet', shown: [300, 432] },
      kept: true,
      reopened: [820, 1180],
      label: 'Preview size: Tablet',
    })
  } finally {
    await rm(output, { recursive: true, force: true })
  }
}, 30_000)
