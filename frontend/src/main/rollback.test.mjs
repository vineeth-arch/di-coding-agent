/* global Bun */
// Runs the real rollback script with sh against temp folders. `open` is a fake on PATH.
import { expect, mock, test } from 'bun:test'
import { spawn } from 'node:child_process'
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, utimesSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

mock.module('electron', () => ({ app: { isPackaged: false, getVersion: () => '0.1.5', getPath: () => '/nonexistent' } }))
const { rollbackScript } = await import('./forkUpdater')

const BEGAN = Math.floor(Date.now() / 1000) - 60
const timing = { wait: 1, limit: 6, fresh: 3, poll: 1, grace: 1 }

function fixture() {
  const root = mkdtempSync(join(tmpdir(), 'dia-rollback-'))
  const target = join(root, "it's Design Insaeit Agent.app")
  const data = join(root, 'data')
  for (const [bundle, content] of [[target, 'new'], [`${target}.old`, 'old']]) {
    mkdirSync(join(bundle, 'Contents'), { recursive: true })
    writeFileSync(join(bundle, 'Contents', 'Info.plist'), content)
  }
  writeFileSync(join(`${target}.old`, '.pending'), '')
  mkdirSync(join(data, 'backups', 'db'), { recursive: true })
  mkdirSync(join(root, 'bin'))
  writeFileSync(join(root, 'bin', 'open'), `#!/bin/sh\ncat "$1/Contents/Info.plist" > "${root}/opened"\n`)
  chmodSync(join(root, 'bin', 'open'), 0o755)
  const run = () =>
    new Promise((resolve) => {
      spawn('/bin/sh', ['-c', rollbackScript(target, data, BEGAN, timing)], {
        env: { PATH: `${join(root, 'bin')}:/usr/bin:/bin` },
        stdio: 'ignore',
      }).on('exit', resolve)
    })
  const read = (path) => (existsSync(path) ? readFileSync(path, 'utf8') : null)
  return { root, target, data, run, read, cleanup: () => rmSync(root, { recursive: true, force: true }) }
}

function seedDatabases(data, createdAt, dir) {
  for (const name of ['jaz.sqlite', 'jazmem.sqlite']) {
    writeFileSync(join(data, name), `upgraded ${name}`)
    writeFileSync(join(data, `${name}-wal`), 'wal')
    writeFileSync(join(data, `${name}-shm`), 'shm')
    mkdirSync(dir, { recursive: true })
    writeFileSync(join(dir, name), `backup ${name}`)
  }
  writeFileSync(
    join(data, 'backups', 'db', 'latest.json'),
    JSON.stringify({ dir, from_version: '1', to_version: '2', created_at: createdAt }),
  )
}

test('rollback restores the databases backed up during this update', async () => {
  for (const createdAt of [
    new Date((BEGAN + 10) * 1000).toISOString(),
    new Date((BEGAN + 10 + 19800) * 1000).toISOString().replace(/\.\d+Z$/, '.123456789+05:30'),
  ]) {
    const f = fixture()
    try {
      seedDatabases(f.data, createdAt, join(f.data, 'backups', 'db', "v1 it's"))
      await f.run()
      expect(f.read(join(f.root, 'opened'))).toBe('old')
      for (const name of ['jaz.sqlite', 'jazmem.sqlite']) {
        expect(f.read(join(f.data, name))).toBe(`backup ${name}`)
        expect(f.read(join(f.data, `${name}.failed-update`))).toBe(`upgraded ${name}`)
        expect(f.read(join(f.data, `${name}-wal`))).toBeNull()
        expect(f.read(join(f.data, `${name}-shm`))).toBeNull()
      }
    } finally {
      f.cleanup()
    }
  }
}, 20_000)

test('rollback restores the main database when no memory database was backed up', async () => {
  const f = fixture()
  try {
    const dir = join(f.data, 'backups', 'db', 'v1')
    seedDatabases(f.data, new Date((BEGAN + 10) * 1000).toISOString(), dir)
    rmSync(join(dir, 'jazmem.sqlite'))
    await f.run()
    expect(f.read(join(f.data, 'jaz.sqlite'))).toBe('backup jaz.sqlite')
    expect(f.read(join(f.data, 'jaz.sqlite.failed-update-wal'))).toBe('wal')
    expect(f.read(join(f.data, 'jazmem.sqlite'))).toBe('upgraded jazmem.sqlite')
  } finally {
    f.cleanup()
  }
}, 20_000)

test('rollback leaves the databases alone for an older backup or an incomplete one', async () => {
  for (const [createdAt, complete] of [[BEGAN - 3600, true], [BEGAN + 10, false]]) {
    const f = fixture()
    try {
      const dir = join(f.data, 'backups', 'db', 'v1')
      seedDatabases(f.data, new Date(createdAt * 1000).toISOString(), dir)
      if (!complete) rmSync(join(dir, 'jaz.sqlite'))
      await f.run()
      expect(f.read(join(f.root, 'opened'))).toBe('old')
      expect(f.read(join(f.data, 'jaz.sqlite'))).toBe('upgraded jaz.sqlite')
      expect(f.read(join(f.data, 'jaz.sqlite-wal'))).toBe('wal')
    } finally {
      f.cleanup()
    }
  }
}, 20_000)

test('rollback waits for a running database upgrade, but not forever', async () => {
  for (const finishes of [true, false]) {
    const f = fixture()
    const marker = join(f.data, 'backups', 'db', '.migrating')
    writeFileSync(marker, '')
    const refresh = setInterval(() => utimesSync(marker, new Date(), new Date()), 500)
    try {
      const started = Date.now()
      const done = f.run()
      await Bun.sleep(3_000)
      expect(f.read(join(f.root, 'opened'))).toBeNull()
      if (finishes) {
        clearInterval(refresh)
        rmSync(marker)
        rmSync(join(`${f.target}.old`, '.pending')) // the new version became healthy
      }
      await done
      expect(f.read(join(f.root, 'opened'))).toBe(finishes ? null : 'old')
      if (!finishes) expect(Date.now() - started).toBeGreaterThanOrEqual(5_000)
    } finally {
      clearInterval(refresh)
      f.cleanup()
    }
  }
}, 40_000)

test('rollback stops the failed version before touching its databases', async () => {
  const f = fixture()
  const binary = join(f.target, 'Contents', 'fake-backend')
  // argv0 inside the new bundle, as its real processes would have
  const running = spawn(process.execPath, ['-e', 'setInterval(() => {}, 1000)'], { argv0: binary, stdio: 'ignore' })
  try {
    const exited = new Promise((resolve) => running.once('exit', (_code, signal) => resolve(signal)))
    seedDatabases(f.data, new Date((BEGAN + 10) * 1000).toISOString(), join(f.data, 'backups', 'db', 'v1'))
    await f.run()
    expect(await Promise.race([exited, Bun.sleep(1_000).then(() => 'still running')])).toBe('SIGTERM')
  } finally {
    running.kill('SIGKILL')
    f.cleanup()
  }
}, 20_000)
