/* global Bun */
// Drives the real backend.ts against fake backend processes on a free port in a temp folder.
// Nothing here may reach the installed app: port, data root and userData are all replaced.
import { afterAll, afterEach, expect, mock, test } from 'bun:test'
import { spawn } from 'node:child_process'
import { EventEmitter } from 'node:events'
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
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
  if (c.hang === process.pid || c.hang === 'all') await new Promise(() => {})
  return Response.json({ ok: true, instance_id: c.instanceId ?? process.env.JAZ_INSTANCE_ID, version: c.version ?? 'v0.1.24',
    draining: c.draining === process.pid, auth_required: false, capabilities: { thread_marks: true }, pid: process.pid })
} })
process.stderr.write('WARN plugin sync failed\\n')
appendFileSync(dir + '/spawns', process.pid + '\\n')
`)

const shell = join(dir, 'shell.sh')
// While the file shellHang exists, the shell ignores SIGTERM for 15 s, as an interactive one does.
writeFileSync(shell, `#!/bin/sh
if [ -e "${dir}/shellHang" ]; then trap '' TERM; for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do sleep 1; done; fi
echo run >> "${dir}/shellRuns"\nsleep 1\nprintf '\\n__JAZ_ENV__PATH=%s' "$PATH"\n`)
chmodSync(shell, 0o755)
process.env.SHELL = shell
process.env.DICODING_HOME = join(dir, 'root')
mkdirSync(join(dir, 'root'))

const powerMonitor = new EventEmitter()
const app = { isPackaged: false, getVersion: () => '0.1.24', getPath: () => dir }
mock.module('electron', () => ({
  app,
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

const timing = { ...backend.backendTiming }
afterEach(async () => {
  Object.assign(backend.backendTiming ?? {}, timing)
  control({})
  await backend.terminateLocalBackend({ timeoutMs: 1_000, forceTimeoutMs: 1_000 }, 'test')
  for (const pid of spawns()) if (alive(pid)) process.kill(pid, 'SIGKILL')
  rmSync(join(dir, 'spawns'), { force: true })
  rmSync(join(dir, 'local-backend.pid'), { force: true })
  statuses.length = 0
  await until(async () => !(await health()))
})
afterAll(() => rmSync(dir, { recursive: true, force: true }))

// These two must stay first: the login shell is read until it succeeds once.
test('a login shell that hangs delays the start by its time limit, and is read again later', async () => {
  writeFileSync(join(dir, 'shellHang'), '')
  const began = Date.now()
  try {
    expect((await backend.startLocalBackend()).ok).toBe(true)
  } finally {
    rmSync(join(dir, 'shellHang'))
  }
  expect(Date.now() - began).toBeLessThan(8_000)
  expect(existsSync(join(dir, 'shellRuns'))).toBe(false)
}, 30_000)

test('reading the login shell does not freeze the app and happens once', async () => {
  let ticks = 0
  const interval = setInterval(() => ticks++, 50)
  const started = backend.startLocalBackend()
  await Bun.sleep(800)
  clearInterval(interval)
  expect(ticks).toBeGreaterThan(8)
  expect((await started).ok).toBe(true)
  await backend.terminateLocalBackend({ timeoutMs: 2_000 }, 'test')
  expect((await backend.startLocalBackend()).ok).toBe(true)
  expect(readFileSync(join(dir, 'shellRuns'), 'utf8').trim().split('\n')).toHaveLength(1)
})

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

test('a killed backend is not explained by unrelated output', async () => {
  expect((await backend.startLocalBackend()).ok).toBe(true)
  process.kill(spawns()[0], 'SIGKILL')
  const status = await until(() => statuses.find((s) => s.state === 'restarting'))
  expect(status.reason).toBe('backend was killed by SIGKILL')
})

test('an intentional stop never restarts', async () => {
  expect((await backend.startLocalBackend()).ok).toBe(true)
  await backend.terminateLocalBackend({ timeoutMs: 2_000 }, 'quit')
  await Bun.sleep(900)
  expect(spawns()).toHaveLength(1)
  expect(backend.getBackendStatus().state).toBe('stopped')
})

const hang = (pid) => control({ hang: pid })
const fast = () => Object.assign(backend.backendTiming ?? {}, { pollMs: 100, hangMs: 800, healthMs: 200 })
const migratingFile = join(dir, 'root', 'backups', 'db', '.migrating')

test('a hung backend is replaced only after failing continuously', async () => {
  fast()
  expect((await backend.startLocalBackend()).ok).toBe(true)
  const [pid] = spawns()
  hang(pid)
  await Bun.sleep(500)
  expect(alive(pid)).toBe(true)
  await until(() => spawns().length === 2 && !alive(pid), 5_000)
})

test('waking up or a delayed poll restarts the hang window', async () => {
  fast()
  expect(await backend.startLocalBackend()).toMatchObject({ ok: true })
  const [pid] = spawns()
  hang(pid)
  for (const event of ['resume', 'unlock-screen', 'resume', 'unlock-screen']) {
    await Bun.sleep(400)
    powerMonitor.emit(event)
  }
  expect(alive(pid)).toBe(true)
  const realNow = Date.now
  let skew = 0
  Date.now = () => realNow() + skew
  try {
    for (let i = 0; i < 4; i++) {
      await Bun.sleep(400)
      skew += 60_000
    }
    expect(alive(pid)).toBe(true)
  } finally {
    Date.now = realNow
  }
}, 20_000)

test('a backend upgrading its database is not treated as hung', async () => {
  fast()
  expect((await backend.startLocalBackend()).ok).toBe(true)
  const [pid] = spawns()
  mkdirSync(join(dir, 'root', 'backups', 'db'), { recursive: true })
  writeFileSync(migratingFile, new Date().toISOString())
  try {
    hang(pid)
    await Bun.sleep(1_600)
    expect(alive(pid)).toBe(true)
  } finally {
    rmSync(migratingFile)
  }
})

test('a start gets its full time after a database upgrade ends', async () => {
  fast()
  backend.backendTiming.startMs = 300 // 1.5 s in a dev build
  control({ hang: 'all' })
  mkdirSync(join(dir, 'root', 'backups', 'db'), { recursive: true })
  writeFileSync(migratingFile, new Date().toISOString())
  try {
    const started = backend.startLocalBackend()
    await Bun.sleep(2_200)
    rmSync(migratingFile)
    await Bun.sleep(600)
    control({})
    expect((await started).ok).toBe(true)
    expect(spawns()).toHaveLength(1)
  } finally {
    rmSync(migratingFile, { force: true })
  }
}, 20_000)

test('a backend that never becomes healthy ends in failed, not in starting', async () => {
  fast()
  backend.backendTiming.startMs = 600
  control({ hang: 'all' })
  expect((await backend.startLocalBackend()).ok).toBe(false)
  await until(() => backend.getBackendStatus().state === 'failed', 20_000)
  expect(spawns()).toHaveLength(4)
  expect(spawns().filter(alive)).toHaveLength(0)
  // Retry works from failed
  control({})
  expect(await backend.startLocalBackend()).toMatchObject({ ok: true })
  expect(backend.getBackendStatus().state).toBe('ready')
}, 30_000)

test('a restart that never becomes healthy ends in failed, not in restarting', async () => {
  fast()
  expect((await backend.startLocalBackend()).ok).toBe(true)
  backend.backendTiming.startMs = 600
  control({ hang: 'all' })
  await crash()
  await until(() => backend.getBackendStatus().state === 'failed', 20_000)
}, 30_000)

test('a start right after a stop does not reuse the stopped attempt', async () => {
  const first = backend.startLocalBackend()
  await until(() => spawns().length === 1)
  await backend.terminateLocalBackend({ timeoutMs: 2_000 }, 'test')
  expect(await backend.startLocalBackend()).toMatchObject({ ok: true })
  expect((await first).ok).toBe(false)
})

test('a changed local key is handed over before ready is announced', async () => {
  const auth = join(dir, 'root', 'auth.json')
  const seen = []
  backend.onBackendKeyChange?.(async (key) => {
    await Bun.sleep(50)
    seen.push([key, backend.getBackendStatus().state])
  })
  writeFileSync(auth, JSON.stringify({ api_key: 'first' }))
  try {
    expect((await backend.startLocalBackend()).ok).toBe(true)
    writeFileSync(auth, JSON.stringify({ api_key: 'second' }))
    await crash()
    await until(() => backend.getBackendStatus().state === 'restarting')
    await until(() => backend.getBackendStatus().state === 'ready')
    expect(seen).toEqual([['second', 'restarting']])
  } finally {
    rmSync(auth)
  }
})

// A backend this app did not spawn in this session: same executable unless a stranger path is given.
const runElsewhere = async (command = process.execPath) => {
  const proc = spawn(command, [fakeScript, String(port), dir], { stdio: 'ignore', env: { PATH: process.env.PATH } })
  await until(health)
  return proc.pid
}
const stranger = join(dir, 'stranger')
symlinkSync(process.execPath, stranger)
const pidFile = join(dir, 'local-backend.pid')
const sleeper = async (command = process.execPath) => {
  const proc = spawn(command, ['-e', 'setInterval(() => {}, 1000)'], { stdio: 'ignore', detached: true })
  await Bun.sleep(150)
  return proc
}

test('every spawn gets a fresh instance id', async () => {
  await backend.startLocalBackend()
  const first = (await health()).instance_id
  await backend.terminateLocalBackend({ timeoutMs: 2_000 }, 'test')
  await backend.startLocalBackend()
  const second = (await health()).instance_id
  expect(first).toBeTruthy()
  expect(second).toBeTruthy()
  expect(second).not.toBe(first)
})

test('a health answer from another instance is not taken for our backend', async () => {
  backend.backendTiming.startMs = 900
  control({ instanceId: 'someone-else' })
  expect((await backend.startLocalBackend()).ok).toBe(false)
})

test('adopts a running backend of the app version, or a dev one in a dev build', async () => {
  for (const version of ['v0.1.24', 'dev']) {
    control({ version })
    const pid = await runElsewhere()
    expect((await backend.startLocalBackend()).ok).toBe(true)
    expect(spawns()).toEqual([pid])
    process.kill(pid, 'SIGKILL')
    await until(async () => !(await health()))
    await backend.terminateLocalBackend({}, 'test')
    rmSync(join(dir, 'spawns'))
  }
})

test('replaces our own backend of another version, and a dev one in a packaged build', async () => {
  for (const [version, packaged] of [['v0.1.1', false], ['dev', true]]) {
    control({ version })
    app.isPackaged = packaged
    try {
      const pid = await runElsewhere()
      const started = backend.startLocalBackend()
      await until(() => spawns().length === 2)
      control({})
      expect((await started).ok).toBe(true)
      expect(alive(pid)).toBe(false)
    } finally {
      app.isPackaged = false
    }
    await backend.terminateLocalBackend({ timeoutMs: 2_000 }, 'test')
    rmSync(join(dir, 'spawns'))
  }
})

test('waits for a draining backend to leave, then starts a new one', async () => {
  const pid = await runElsewhere()
  control({ draining: pid })
  const started = backend.startLocalBackend()
  await Bun.sleep(700)
  expect(spawns()).toEqual([pid])
  expect(alive(pid)).toBe(true)
  process.kill(pid, 'SIGKILL')
  expect((await started).ok).toBe(true)
  expect(spawns()).toHaveLength(2)
})

test('never signals a program on the port that is not our backend', async () => {
  for (const extra of [{ version: 'v0.0.1' }, { hang: 'all' }]) {
    control({})
    const pid = await runElsewhere(stranger)
    control(extra)
    const result = await backend.startLocalBackend()
    expect(result.ok).toBe(false)
    expect(result.error).toContain(String(port))
    expect(backend.getBackendStatus()).toMatchObject({ state: 'failed', reason: result.error })
    expect(alive(pid)).toBe(true)
    expect(spawns()).toEqual([pid])
    process.kill(pid, 'SIGKILL')
    await until(async () => !(await health()))
    await backend.terminateLocalBackend({}, 'test')
    rmSync(join(dir, 'spawns'))
  }
}, 20_000)

test('a PID file never leads to signalling a stranger', async () => {
  const other = await sleeper(stranger)
  const reused = await sleeper()
  try {
    for (const record of [
      String(other.pid),
      JSON.stringify({ pid: reused.pid, startedAt: 'Thu Jan  1 00:00:00 1970' }),
    ]) {
      writeFileSync(pidFile, record)
      expect((await backend.startLocalBackend()).ok).toBe(true)
      expect(alive(other.pid)).toBe(true)
      expect(alive(reused.pid)).toBe(true)
      await backend.terminateLocalBackend({ timeoutMs: 2_000 }, 'test')
      await until(async () => !(await health()))
    }
  } finally {
    other.kill('SIGKILL')
    reused.kill('SIGKILL')
  }
})

test('reaps its own orphan, from a new or an old-format PID file', async () => {
  await backend.startLocalBackend()
  const record = JSON.parse(readFileSync(pidFile, 'utf8'))
  expect(record).toMatchObject({ pid: spawns()[0], startedAt: expect.any(String) })
  await backend.terminateLocalBackend({ timeoutMs: 2_000 }, 'test')

  const orphan = await sleeper()
  const exited = new Promise((resolve) => orphan.once('exit', resolve))
  writeFileSync(pidFile, String(orphan.pid))
  await backend.startLocalBackend()
  await exited
  expect(orphan.signalCode).toBe('SIGTERM')
})

test('the PID file stays until the process has really exited', async () => {
  await backend.startLocalBackend()
  const [pid] = spawns()
  control({ termDelayMs: 600 })
  const stopped = backend.terminateLocalBackend({ timeoutMs: 3_000 }, 'quit')
  await Bun.sleep(200)
  expect(alive(pid)).toBe(true)
  expect(existsSync(pidFile)).toBe(true)
  await stopped
  await until(() => !existsSync(pidFile), 1_000)
})
