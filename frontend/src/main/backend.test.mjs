/* global Bun */
// Drives the real backend.ts against fake backend processes on a free port in a temp folder.
// Nothing here may reach the installed app: port, data root and userData are all replaced.
import { afterAll, afterEach, expect, mock, test } from 'bun:test'
import { spawn } from 'node:child_process'
import { EventEmitter } from 'node:events'
import { appendFileSync, chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const dir = mkdtempSync(join(tmpdir(), 'dia-backend-'))
const probe = Bun.serve({ port: 0, fetch: () => new Response() })
const port = probe.port
probe.stop(true)
if (port === 5399 || port === 5398) throw new Error('refusing to test on a real backend port')
const url = `http://127.0.0.1:${port}`

const fakeScript = join(dir, 'fakeBackend.mjs')
writeFileSync(fakeScript, `
import { appendFileSync, readFileSync } from 'node:fs'
const [port, dir] = process.argv.slice(2)
const control = () => { try { return JSON.parse(readFileSync(dir + '/control.json', 'utf8')) } catch { return {} } }
process.on('SIGTERM', () => { if (!control().ignoreTerm) setTimeout(() => process.exit(0), control().termDelayMs ?? 0) })
Bun.serve({ port: Number(port), hostname: '127.0.0.1', async fetch(req) {
  const c = control()
  if (new URL(req.url).pathname === '/crash') {
    process.stderr.write('fatal: token=hunter2hunter2 database is locked\\\\n')
    setTimeout(() => process.exit(3), 10)
    return new Response('bye')
  }
  if (c.hang === process.pid) await new Promise(() => {})
  return Response.json({ ok: true, instance_id: c.instanceId ?? process.env.JAZ_INSTANCE_ID, version: c.version ?? 'v0.1.24',
    draining: c.draining === process.pid, auth_required: false, capabilities: { thread_marks: true }, pid: process.pid })
} })
appendFileSync(dir + '/spawns', process.pid + '\\n')
`)

const shell = join(dir, 'shell.sh')
writeFileSync(shell, `#!/bin/sh\necho run >> "${dir}/shellRuns"\nsleep 1\nprintf '\\n__JAZ_ENV__PATH=%s' "$PATH"\n`)
chmodSync(shell, 0o755)
process.env.SHELL = shell
process.env.DICODING_HOME = join(dir, 'root')
mkdirSync(join(dir, 'root'))

const powerMonitor = new EventEmitter()
mock.module('electron', () => ({
  app: { isPackaged: false, getVersion: () => '0.1.24', getPath: () => dir },
  powerMonitor,
  webContents: {},
}))
mock.module('../shared/localBackend', () => ({
  LOCAL_BACKEND_URL: url,
  LOCAL_BACKEND_SCHEME: 'dicoding-local',
  LOCAL_BACKEND_TRANSPORT_URL: 'dicoding-local://backend',
  MCP_WIDGET_SCHEME: 'dicoding-widget',
}))
mock.module('./backendCommand', () => ({
  localBackendCommand: () => ({ command: process.execPath, args: [fakeScript, String(port), dir], cwd: dir }),
}))
mock.module('./notificationStream', () => ({ createBackendEventStream: () => ({ follow() {}, stop() {}, reconnect() {} }) }))
mock.module('./powerActivity', () => ({ setPowerActivity() {} }))
const backend = await import('./backend')

const statuses = []
backend.onBackendStatus?.((status) => statuses.push(status))
const control = (value) => writeFileSync(join(dir, 'control.json'), JSON.stringify(value))
const spawns = () => (existsSync(join(dir, 'spawns')) ? readFileSync(join(dir, 'spawns'), 'utf8').trim().split('\n').map(Number) : [])
const health = async () => {
  try {
    return await (await fetch(`${url}/health`, { signal: AbortSignal.timeout(300) })).json()
  } catch {
    return null
  }
}
const alive = (pid) => {
  try {
    process.kill(pid, 0)
    return true
  } catch {
    return false
  }
}
async function until(check, ms = 8_000) {
  const end = Date.now() + ms
  while (Date.now() < end) {
    const value = await check()
    if (value) return value
    await Bun.sleep(25)
  }
  throw new Error('condition not met')
}
const crash = async () => {
  const count = spawns().length
  await fetch(`${url}/crash`)
  return count
}

afterEach(async () => {
  control({})
  await backend.terminateLocalBackend({ timeoutMs: 1_000, forceTimeoutMs: 1_000 }, 'test')
  for (const pid of spawns()) if (alive(pid)) process.kill(pid, 'SIGKILL')
  rmSync(join(dir, 'spawns'), { force: true })
  rmSync(join(dir, 'local-backend.pid'), { force: true })
  statuses.length = 0
  await until(async () => !(await health()))
})
afterAll(() => rmSync(dir, { recursive: true, force: true }))

test('a crashed backend restarts after 0.5, 2 and 5 s, then reports why it gave up', async () => {
  expect((await backend.startLocalBackend()).ok).toBe(true)
  const delays = []
  for (let attempt = 1; attempt <= 3; attempt++) {
    const count = await crash()
    const status = await until(() => statuses.find((s) => s.state === 'restarting' && s.attempt === attempt))
    delays.push(Math.round((status.nextRetryAt - Date.now()) / 100) / 10)
    await until(async () => spawns().length > count && (await health()))
    await until(() => backend.getBackendStatus().state === 'ready')
  }
  expect(delays).toEqual([0.5, 2, 5])
  await crash()
  const failed = await until(() => statuses.find((s) => s.state === 'failed'))
  expect(failed.reason).toContain('code 3')
  expect(failed.reason).toContain('database is locked')
  expect(failed.reason).not.toContain('hunter2')
  expect(readFileSync(failed.logPath, 'utf8')).toContain('database is locked')
  expect(readFileSync(failed.logPath, 'utf8')).not.toContain('hunter2')
  await Bun.sleep(700)
  expect(spawns()).toHaveLength(4)

  // an explicit start resets the count
  expect((await backend.startLocalBackend()).ok).toBe(true)
  statuses.length = 0
  await crash()
  await until(() => statuses.find((s) => s.state === 'restarting' && s.attempt === 1))
}, 40_000)

test('an intentional stop never restarts', async () => {
  expect((await backend.startLocalBackend()).ok).toBe(true)
  await backend.terminateLocalBackend({ timeoutMs: 2_000 }, 'quit')
  await Bun.sleep(900)
  expect(spawns()).toHaveLength(1)
  expect(backend.getBackendStatus().state).toBe('stopped')
})
