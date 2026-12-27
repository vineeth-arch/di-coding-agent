import { expect, mock, test } from 'bun:test'
import { mkdtemp, readFile, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const dir = await mkdtemp(join(tmpdir(), 'dia-diag-'))
mock.module('electron', () => ({ app: { getPath: () => dir }, webContents: {} }))
const { logMain } = await import('./diagnostics')

test('main.log never receives secrets', async () => {
  try {
    logMain('request failed', new Error('GET /x?token=hunter2hunter2'))
    const log = await readFile(join(dir, 'logs', 'main.log'), 'utf8')
    expect(log).toContain('request failed')
    expect(log).not.toContain('hunter2')
  } finally {
    await rm(dir, { recursive: true, force: true })
  }
})
