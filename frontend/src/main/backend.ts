import { execFile, execFileSync, type ChildProcess, spawn } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { mkdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { promisify } from 'node:util'
import { app, powerMonitor } from 'electron'
import { createBackendEventStream } from '@main/notificationStream'
import { setPowerActivity } from '@main/powerActivity'
import { logMain, logsDir } from './diagnostics'
import { appendLog, redact } from './logFile'
import { localBackendCommand } from './backendCommand'
import { processIdentity } from './processIdentity'
import { dataRoot } from './dataRoot'
import { LOCAL_BACKEND_URL } from '@shared/localBackend'
import type { BackendStatus } from '@shared/backendStatus'

const LOCAL_HEALTH_URL = `${LOCAL_BACKEND_URL}/health`
// Mutable so that tests do not have to wait out the real windows.
export const backendTiming = { startMs: 60_000, healthMs: 2_000, pollMs: 5_000, hangMs: 30_000, stopMs: 20_000, drainMs: 30_000 }
const RESTART_DELAYS_MS = [500, 2_000, 5_000]
const FAILURE_WINDOW_MS = 5 * 60_000
const LOGIN_ENV_KEYS = ['PATH', 'JAZ_BUNDLED_TELEGRAM_APP_ID', 'JAZ_BUNDLED_TELEGRAM_APP_HASH'] as const

let child: ChildProcess | null = null
let exitError: string | null = null
let outputTail = ''
// True from a start request until an intentional stop; only then is an exit unexpected.
let wanted = false
let starting: Promise<LocalBackendResult> | null = null
// Bumped by every intentional stop, so that a start already under way gives up.
let generation = 0
let restartTimer: NodeJS.Timeout | null = null
let failures: number[] = []
let status: BackendStatus = { state: 'stopped' }
const statusListeners = new Set<(status: BackendStatus) => void>()
let readyKey: string | undefined
let keyChanged: (key: string) => Promise<void> = async () => {}
let healthTimer: NodeJS.Timeout | null = null
let failingSince: number | null = null
let hungReason: string | null = null
let instanceID = ''
let startupKey = ''
let startupRoot = ''
const backendWork = {}
const activity = createBackendEventStream(
  '/v1/local/events?activity=1',
  (value) => typeof value === 'boolean' ? value : null,
  (working) => setPowerActivity(backendWork, working),
  () => setPowerActivity(backendWork, false),
)
function stopActivityStream(): void {
  activity.stop()
  powerMonitor.removeListener('resume', activity.reconnect)
}

const backendLogPath = (): string => join(logsDir(), 'backend.log')

export function getBackendStatus(): BackendStatus {
  return status
}

export function onBackendStatus(listener: (status: BackendStatus) => void): void {
  statusListeners.add(listener)
}

// Awaited before 'ready', so windows never probe the new backend with the old key.
export function onBackendKeyChange(handler: (key: string) => Promise<void>): void {
  keyChanged = handler
}

async function announceReady(key = ''): Promise<void> {
  const previous = readyKey
  readyKey = key
  if (previous !== undefined && previous !== key) {
    await keyChanged(key).catch((error: unknown) => logMain('local backend key handover failed', error))
  }
  if (wanted) setStatus({ state: 'ready' })
}

function setStatus(next: BackendStatus): void {
  status = { ...next, logPath: backendLogPath() }
  for (const listener of statusListeners) listener(status)
}

function recordFailure(reason: string): void {
  // Whatever start is still waiting belongs to the process that just died.
  starting = null
  const now = Date.now()
  failures = [...failures.filter((at) => now - at < FAILURE_WINDOW_MS), now]
  const delay = RESTART_DELAYS_MS[failures.length - 1]
  if (delay === undefined) {
    backendLog('giving up after repeated failures', { reason })
    setStatus({ state: 'failed', reason })
    return
  }
  setStatus({ state: 'restarting', reason, attempt: failures.length, nextRetryAt: now + delay })
  restartTimer = setTimeout(() => {
    restartTimer = null
    void ensureBackend()
  }, delay)
}

// The backend refreshes this file every few seconds while it upgrades its database.
function migrating(): boolean {
  try {
    const file = join(startupRoot || dataRoot(), 'backups', 'db', '.migrating')
    return Date.now() - statSync(file).mtimeMs < 30_000
  } catch {
    return false
  }
}

function resetHangWindow(): void {
  failingSince = null
}

function unwatchHealth(): void {
  if (healthTimer) clearTimeout(healthTimer)
  healthTimer = null
  powerMonitor.removeListener('resume', resetHangWindow)
  powerMonitor.removeListener('unlock-screen', resetHangWindow)
}

function watchHealth(): void {
  unwatchHealth()
  resetHangWindow()
  powerMonitor.on('resume', resetHangWindow)
  powerMonitor.on('unlock-screen', resetHangWindow)
  const schedule = (): void => {
    const due = Date.now() + backendTiming.pollMs
    const timer = setTimeout(async () => {
      // A late timer or a slow request means the machine slept or the clock moved: start counting again.
      const start = Date.now()
      if (start - due > 2 * backendTiming.pollMs) resetHangWindow()
      const health = await readHealth()
      if (healthTimer !== timer) return
      if (Date.now() - start > backendTiming.healthMs + 2 * backendTiming.pollMs) resetHangWindow()
      if (health?.ok && (!child || health.instanceID === instanceID)) resetHangWindow()
      else failingSince ??= Date.now()
      if (failingSince !== null && Date.now() - failingSince >= backendTiming.hangMs && !migrating()) void replaceHung()
      else schedule()
    }, backendTiming.pollMs)
    healthTimer = timer
  }
  schedule()
}

async function replaceHung(reason = 'backend stopped responding'): Promise<void> {
  unwatchHealth()
  backendLog('replacing hung backend', { pid: child?.pid })
  const proc = child
  if (!proc) {
    stopActivityStream()
    recordFailure(reason)
    return
  }
  hungReason = reason
  signalBackendProcess(proc, 'SIGTERM')
  if (!(await waitForExit(proc, 5_000))) signalBackendProcess(proc, 'SIGKILL')
}

function clearRestart(): void {
  if (restartTimer) clearTimeout(restartTimer)
  restartTimer = null
}

type HealthStatus = {
  ok: boolean
  authRequired: boolean
  instanceID: string
  version: string
  draining: boolean
}

type LocalBackendResult = {
  ok: boolean
  url?: string
  key?: string
  error?: string
}

type TerminateOptions = {
  timeoutMs?: number
  forceTimeoutMs?: number
}

type BackendSpawnSpec = {
  command: string
  args: string[]
  cwd: string
  packaged: boolean
}

type LogValue = string | number | boolean | null | undefined

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

const pidFilePath = (): string => join(app.getPath('userData'), 'local-backend.pid')
const authFilePath = (root = dataRoot()): string => join(root, 'auth.json')

function backendLog(message: string, fields: Record<string, LogValue> = {}): void {
  const suffix = Object.entries(fields)
    .filter(([, value]) => value !== undefined && value !== '')
    .map(([key, value]) => `${key}=${formatLogValue(value)}`)
    .join(' ')
  logMain(`local backend ${message}${suffix ? ` ${suffix}` : ''}`)
}

function formatLogValue(value: LogValue): string {
  if (typeof value === 'string') return JSON.stringify(value)
  return String(value)
}

let loginEnv: Promise<NodeJS.ProcessEnv> | null = null

// An interactive login shell can take seconds, so it is read without blocking, until it succeeds once.
async function readLoginEnv(): Promise<NodeJS.ProcessEnv> {
  const env: NodeJS.ProcessEnv = {}
  if (process.platform !== 'darwin') return env
  const shell = process.env['SHELL']?.trim() || '/bin/zsh'
  try {
    const run = promisify(execFile)(shell, ['-l', '-i', '-c', loginShellEnvCommand()], {
      encoding: 'utf8',
      timeout: 3_000,
      // An interactive shell ignores SIGTERM.
      killSignal: 'SIGKILL',
    })
    run.child.stdin?.end()
    for (const entry of (await run).stdout.split(/\r?\n/)) {
      if (!entry.startsWith('__JAZ_ENV__')) continue
      const index = entry.indexOf('=')
      if (index <= '__JAZ_ENV__'.length) continue
      const key = entry.slice('__JAZ_ENV__'.length, index)
      if (!isLoginEnvKey(key)) continue
      const value = entry.slice(index + 1).trim()
      if (value) env[key] = value
    }
  } catch (err) {
    // Keep LaunchServices env for this start; the next one reads the shell again.
    loginEnv = null
    backendLog('login shell not read', { reason: (err as { killed?: boolean }).killed ? 'timed out' : 'failed' })
  }
  return env
}

function loginShellEnvCommand(): string {
  return LOGIN_ENV_KEYS.map((key) => `printf "\\n__JAZ_ENV__${key}=%s" "$${key}"`).join('; ')
}

function isLoginEnvKey(value: string): value is (typeof LOGIN_ENV_KEYS)[number] {
  return (LOGIN_ENV_KEYS as readonly string[]).includes(value)
}

type PidRecord = { pid: number; startedAt?: string }

// Older builds wrote a bare number; those only get the executable check.
function readPidRecord(): PidRecord | null {
  let raw: string
  try {
    raw = readFileSync(pidFilePath(), 'utf8').trim()
  } catch {
    return null
  }
  try {
    const value = JSON.parse(raw) as PidRecord | number
    const record = typeof value === 'number' ? { pid: value } : value
    return Number.isInteger(record?.pid) && record.pid > 1 ? record : null
  } catch {
    return null
  }
}

// A PID is only signalled while it still is the program we would start ourselves.
function isOurBackend(pid: number): boolean {
  const identity = processIdentity(pid)
  if (!identity || identity.command !== localBackendCommand(app.isPackaged).command) return false
  const record = readPidRecord()
  return record?.pid !== pid || !record.startedAt || record.startedAt === identity.startedAt
}

async function waitForDeath(alive: () => boolean, timeoutMs: number): Promise<boolean> {
  const deadline = Date.now() + timeoutMs
  while (alive()) {
    if (Date.now() >= deadline) return false
    await sleep(100)
  }
  return true
}

function removePidFile(pid: number | undefined): void {
  const record = readPidRecord()
  if (record && record.pid !== pid) return
  try {
    rmSync(pidFilePath())
  } catch {
    // already gone
  }
}

// The pid file marks a backend WE spawned. If it survives into a new session
// (dev-watcher restart, crash — before-quit never ran), stop that group before
// probing health, or we'd silently adopt a server running stale code.
async function reapOrphan(): Promise<void> {
  const record = readPidRecord()
  if (!record) return
  const { pid } = record
  if (!isOurBackend(pid)) {
    backendLog('orphan pid stale or not ours', { pid })
    removePidFile(pid)
    return
  }
  backendLog('reaping orphan process group', { pid, signal: 'SIGTERM' })
  signalBackendPID(pid, 'SIGTERM')
  if (!(await waitForDeath(() => backendPIDAlive(pid), backendTiming.stopMs))) {
    backendLog('orphan process group still alive after timeout', { pid, signal: 'SIGKILL' })
    signalBackendPID(pid, 'SIGKILL')
    await waitForDeath(() => backendPIDAlive(pid), 1_000)
  }
  removePidFile(pid)
}

function readAuthKey(path: string): string {
  try {
    const body = JSON.parse(readFileSync(path, 'utf8')) as { api_key?: unknown }
    return typeof body.api_key === 'string' ? body.api_key.trim() : ''
  } catch {
    return ''
  }
}

function readLocalAuthKey(): string {
  if (startupKey) return startupKey
  if (startupRoot) return readAuthKey(authFilePath(startupRoot))
  return readAuthKey(authFilePath())
}

async function localBackendStartResult(
  health: HealthStatus,
  source: 'adopted' | 'spawned',
): Promise<LocalBackendResult> {
  const result = await localBackendResult(health, source)
  if (result.ok) {
    backendLog('ready', { source, auth_required: health.authRequired, child_pid: child?.pid })
    if (wanted) watchHealth()
    if (!health.authRequired || result.key) {
      activity.follow({ baseUrl: LOCAL_BACKEND_URL, token: result.key ?? '' })
      powerMonitor.removeListener('resume', activity.reconnect)
      powerMonitor.on('resume', activity.reconnect)
    }
  } else {
    backendLog('start result failed', { source, error: result.error })
  }
  return result
}

function captureStartupLine(line: string): void {
  const text = line.trim()
  const client = text.match(/^client:\s+(.+)$/)
  if (client) {
    try {
      startupKey = new URL(client[1]).searchParams.get('key')?.trim() ?? startupKey
    } catch {
      // ignored; the auth file fallback still applies
    }
    return
  }
  const root = text.match(/^root:\s+(.+)$/)
  if (root) startupRoot = root[1].trim()
}

// Line-buffered so that a secret split across two chunks is still masked.
function captureOutput(stream: NodeJS.ReadableStream, echo: NodeJS.WriteStream, onLine?: (line: string) => void): void {
  let buffer = ''
  const keep = (line: string): void => {
    onLine?.(line)
    const clean = `${redact(line)}\n`
    outputTail = (outputTail + clean).slice(-2_000)
    try {
      appendLog(backendLogPath(), clean)
    } catch {
      // a full or read-only disk must not take the backend down
    }
  }
  stream.on('data', (chunk: Buffer) => {
    echo.write(`[jaz] ${chunk}`)
    const lines = (buffer + chunk.toString()).split(/\r?\n/)
    buffer = lines.pop() ?? ''
    lines.forEach(keep)
  })
  stream.on('end', () => {
    if (buffer) keep(buffer)
    buffer = ''
  })
}

function exitReason(code: number | null, signal: NodeJS.Signals | null): string {
  // A killed process never printed why, so its last output would mislead.
  if (signal) return `backend was killed by ${signal}`
  const tail = outputTail.trim().split('\n').slice(-5).join('\n')
  return `backend exited with code ${code}${tail ? `: ${tail}` : ''}`
}

// The process listening on the backend port (POSIX only; Windows keeps the old backend).
function portListenerPID(): number | null {
  if (process.platform === 'win32') return null
  try {
    const port = new URL(LOCAL_BACKEND_URL).port
    const out = execFileSync('lsof', ['-nP', '-t', `-iTCP:${port}`, '-sTCP:LISTEN'], { encoding: 'utf8', timeout: 3_000 })
    const pid = Number(out.trim().split('\n')[0])
    return Number.isInteger(pid) && pid > 1 ? pid : null
  } catch {
    return null
  }
}

// Clears the port for a new backend. False when something that is not ours holds it.
async function freePort(): Promise<boolean> {
  const pid = portListenerPID()
  if (!pid) return true
  if (!isOurBackend(pid)) return false
  backendLog('replacing backend holding the port', { pid })
  const alive = (): boolean => processIdentity(pid) !== null
  try {
    process.kill(pid, 'SIGTERM')
    if (!(await waitForDeath(alive, backendTiming.stopMs))) process.kill(pid, 'SIGKILL')
  } catch {
    // already gone
  }
  await waitForDeath(() => portListenerPID() === pid, 1_000)
  return true
}

// Only a backend of this app's own version may be shared; dev builds run unversioned ones.
function adoptable(health: HealthStatus): boolean {
  if (health.version === 'dev') return !app.isPackaged
  return health.version.replace(/^v/, '') === app.getVersion()
}

async function readHealth(): Promise<HealthStatus | null> {
  try {
    const res = await fetch(LOCAL_HEALTH_URL, { signal: AbortSignal.timeout(backendTiming.healthMs) })
    if (!res.ok) return null
    const body = (await res.json()) as { ok?: boolean; auth_required?: boolean; instance_id?: string; version?: string; draining?: boolean }
    return {
      ok: body.ok === true,
      authRequired: body.auth_required === true,
      instanceID: body.instance_id ?? '',
      version: body.version ?? '',
      draining: body.draining === true,
    }
  } catch {
    return null
  }
}

async function localBackendResult(
  health: HealthStatus,
  source: 'adopted' | 'spawned',
): Promise<LocalBackendResult> {
  const key = readLocalAuthKey()
  if (health.authRequired && !key) {
    if (source === 'adopted') {
      return { ok: true, url: LOCAL_BACKEND_URL }
    }
    return {
      ok: false,
      error: `Design Insaeit Agent started the backend, but its auth key was not printed and was not readable at ${authFilePath(startupRoot || dataRoot())}.`,
    }
  }
  return { ok: true, url: LOCAL_BACKEND_URL, key: key || undefined }
}

function backendSpawnSpec(): BackendSpawnSpec {
  const { command, args, cwd = dataRoot() } = localBackendCommand(app.isPackaged)
  if (app.isPackaged) {
    // Run from the runtime root so application.yaml and .env can live next to
    // the server's data.
    mkdirSync(cwd, { recursive: true })
  }
  return { command, args, cwd, packaged: app.isPackaged }
}

function spawnBackend(shellEnv: NodeJS.ProcessEnv): ChildProcess {
  const spec = backendSpawnSpec()
  backendLog('spawn start', {
    command: spec.command,
    args: spec.args.join(' '),
    cwd: spec.cwd,
    packaged: spec.packaged,
  })
  return spawn(spec.command, spec.args, {
    cwd: spec.cwd,
    detached: true,
    env: { ...process.env, ...shellEnv, JAZ_INSTANCE_ID: instanceID },
    stdio: ['ignore', 'pipe', 'pipe'],
  })
}

function signalBackendPID(pid: number, signal: NodeJS.Signals): void {
  if (process.platform === 'win32') {
    killWindowsTree(pid, signal === 'SIGKILL')
    return
  }
  signalPOSIXProcessGroup(pid, signal)
}

function signalPOSIXProcessGroup(pid: number, signal: NodeJS.Signals): boolean {
  try {
    process.kill(-pid, signal)
    return true
  } catch {
    return false
  }
}

function backendPIDAlive(pid: number): boolean {
  try {
    process.kill(process.platform === 'win32' ? pid : -pid, 0)
    return true
  } catch {
    return false
  }
}

function killWindowsTree(pid: number, force: boolean): void {
  const args = ['/pid', String(pid), '/t']
  if (force) args.push('/f')
  const killer = spawn('taskkill', args, {
    stdio: 'ignore',
    windowsHide: true,
  })
  killer.on('error', () => {
    try {
      process.kill(pid, force ? 'SIGKILL' : 'SIGTERM')
    } catch {
      // already gone
    }
  })
}

function signalBackendProcess(proc: ChildProcess, signal: NodeJS.Signals): void {
  if (!proc?.pid) return
  if (process.platform === 'win32') {
    killWindowsTree(proc.pid, signal === 'SIGKILL')
    return
  }
  if (signalPOSIXProcessGroup(proc.pid, signal)) return
  try {
    proc.kill(signal)
  } catch {
    // already gone
  }
}

// A backend already signalled but not yet gone, so that a later quit still waits for it.
let stopping: ChildProcess | null = null

function takeLocalBackend(): ChildProcess | null {
  if (child?.pid) stopping = child
  child = null
  return stopping && stopping.exitCode === null && stopping.signalCode === null ? stopping : null
}

function waitForExit(proc: ChildProcess, timeoutMs: number): Promise<boolean> {
  if (proc.exitCode !== null || proc.signalCode !== null) return Promise.resolve(true)
  return new Promise((resolve) => {
    let settled = false
    const done = (exited: boolean): void => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      proc.off('exit', onExit)
      resolve(exited)
    }
    const onExit = (): void => done(true)
    const timer = setTimeout(() => done(false), timeoutMs)
    timer.unref()
    proc.once('exit', onExit)
  })
}

export function startLocalBackend(): Promise<LocalBackendResult> {
  // Asking again after the supervisor gave up is a fresh chance.
  if (status.state === 'failed') failures = []
  wanted = true
  clearRestart()
  return ensureBackend()
}

function ensureBackend(): Promise<LocalBackendResult> {
  if (starting) return starting
  const started = generation
  const attempt = runStart(started)
    .then(async (result) => {
      // Superseded by a stop, or its process died and was counted.
      if (starting !== attempt) return result
      if (result.ok) await announceReady(result.key)
      // Every attempt has to end in ready, failed or a scheduled restart.
      else if (!child) setStatus({ state: 'failed', reason: redact(result.error ?? '') })
      return result
    })
    .finally(() => {
      if (starting === attempt) starting = null
    })
  starting = attempt
  return attempt
}

async function runStart(started: number): Promise<LocalBackendResult> {
  backendLog('start requested', { has_child: Boolean(child), child_pid: child?.pid })
  if (!child) {
    await reapOrphan()
    let health = await readHealth()
    if (health?.ok && health.draining) {
      const deadline = Date.now() + backendTiming.drainMs
      while (health && Date.now() < deadline && started === generation) {
        await sleep(200)
        health = await readHealth()
      }
    }
    if (health?.ok && !health.draining && adoptable(health)) return localBackendStartResult(health, 'adopted')
    if (!(await freePort())) {
      const error = `Port ${new URL(LOCAL_BACKEND_URL).port} is in use by another program, so the backend cannot start.`
      backendLog('port taken', { error })
      return { ok: false, error }
    }
    if (status.state !== 'restarting') setStatus({ state: 'starting' })
    const shellEnv = await (loginEnv ??= readLoginEnv())
    if (started !== generation) return { ok: false, error: 'backend stopped' }
    exitError = null
    hungReason = null
    outputTail = ''
    instanceID = randomUUID()
    startupKey = ''
    startupRoot = ''
    let proc: ChildProcess
    try {
      proc = spawnBackend(shellEnv)
    } catch (err) {
      backendLog('spawn failed', { error: err instanceof Error ? err.message : String(err) })
      recordFailure(redact(err instanceof Error ? err.message : String(err)))
      return { ok: false, error: err instanceof Error ? err.message : String(err) }
    }
    backendLog('spawned child', { pid: proc.pid, packaged: app.isPackaged })
    if (proc.stdout) captureOutput(proc.stdout, process.stdout, captureStartupLine)
    if (proc.stderr) captureOutput(proc.stderr, process.stderr)
    const settle = (reason: () => string): void => {
      if (child !== proc) return
      exitError = hungReason ?? reason()
      unwatchHealth()
      backendLog('child gone', { pid: proc.pid, detail: exitError })
      stopActivityStream()
      child = null
      if (wanted) recordFailure(exitError)
    }
    proc.on('error', (err) => settle(() => redact(err.message)))
    proc.on('exit', (code, signal) => {
      removePidFile(proc.pid)
      // The last stderr lines can arrive after 'exit', but a grandchild may hold the pipe open forever.
      const finish = (): void => settle(() => exitReason(code, signal))
      const timer = setTimeout(finish, 200)
      proc.once('close', () => {
        clearTimeout(timer)
        finish()
      })
    })
    if (proc.pid) {
      try {
        writeFileSync(pidFilePath(), JSON.stringify({ pid: proc.pid, startedAt: processIdentity(proc.pid)?.startedAt }))
        backendLog('pid file written', { pid: proc.pid, pid_file: pidFilePath() })
      } catch {
        backendLog('pid file write failed', { pid: proc.pid, pid_file: pidFilePath() })
        // pid file is best effort; worst case a future session adopts this one
      }
    }
    child = proc
  }

  const proc = child
  // A dev start may compile the backend first.
  const startMs = backendTiming.startMs * (app.isPackaged ? 1 : 5)
  let deadline = Date.now() + startMs
  let authError: string | null = null
  while (Date.now() < deadline) {
    // The full time counts again once a database upgrade ends.
    if (proc && migrating()) deadline = Date.now() + startMs
    if (started !== generation) return { ok: false, error: 'backend stopped' }
    const health = await readHealth()
    if (health?.ok && health.instanceID === instanceID) {
      const result = await localBackendStartResult(health, 'spawned')
      if (result.ok) return result
      authError = result.error ?? null
    }
    if (child !== proc) {
      backendLog('child exited before healthy', { error: exitError ?? 'backend exited' })
      return { ok: false, error: exitError ?? 'backend exited' }
    }
    await new Promise((r) => setTimeout(r, 500))
  }
  backendLog('start timed out', { timeout_ms: backendTiming.startMs })
  const error = authError ?? 'timed out waiting for the backend to become healthy'
  if (proc && child === proc) void replaceHung(error)
  return { ok: false, error }
}

function stopSupervising(): void {
  wanted = false
  generation += 1
  readyKey = undefined
  starting = null
  failures = []
  clearRestart()
  unwatchHealth()
  stopActivityStream()
  setStatus({ state: 'stopped' })
}

export async function terminateLocalBackend(options: TerminateOptions = {}, reason = 'terminate'): Promise<void> {
  stopSupervising()
  const proc = takeLocalBackend()
  if (!proc) {
    backendLog('terminate requested with no spawned child', { reason })
    return
  }
  backendLog('terminate requested', { reason, pid: proc.pid, signal: 'SIGTERM', timeout_ms: options.timeoutMs ?? 0 })
  signalBackendProcess(proc, 'SIGTERM')
  const timeoutMs = options.timeoutMs ?? 0
  if (timeoutMs <= 0) return
  if (await waitForExit(proc, timeoutMs)) {
    backendLog('terminated after signal', { reason, pid: proc.pid, signal: 'SIGTERM' })
    return
  }
  backendLog('terminate timeout', { reason, pid: proc.pid, signal: 'SIGKILL', timeout_ms: timeoutMs })
  signalBackendProcess(proc, 'SIGKILL')
  const forceTimeoutMs = options.forceTimeoutMs ?? 0
  if (forceTimeoutMs > 0 && (await waitForExit(proc, forceTimeoutMs))) {
    backendLog('terminated after force signal', { reason, pid: proc.pid, signal: 'SIGKILL' })
  } else if (forceTimeoutMs > 0) {
    backendLog('terminate force timeout', { reason, pid: proc.pid, signal: 'SIGKILL', timeout_ms: forceTimeoutMs })
  }
}
