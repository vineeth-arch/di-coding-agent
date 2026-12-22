import { expect, mock, test } from 'bun:test'
import { createHash } from 'node:crypto'
import { chmod, mkdtemp, readdir, rm, stat } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

let mockExePath = '/Applications/Design Insaeit Agent.app/Contents/MacOS/Design Insaeit Agent'
mock.module('electron', () => ({
  app: {
    getVersion: () => '0.1.5',
    getPath: () => mockExePath,
    relaunch: () => {},
    exit: () => {},
  },
}))
const {
  ForkUpdater,
  assertInstallTargetWritable,
  cleanupStaleTempDirs,
  fetchWithRetry,
  isNewer,
  parseSha256,
} = await import('./forkUpdater')

function waitForEvent(emitter, event, timeoutMs = 2000) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(`Timed out waiting for ${event}`)), timeoutMs)
    emitter.once(event, (payload) => {
      clearTimeout(timer)
      resolve(payload)
    })
  })
}

test('isNewer compares release tags numerically', () => {
  expect(isNewer('v0.1.10', '0.1.9')).toBe(true)
  expect(isNewer('0.2.0', '0.1.99')).toBe(true)
  expect(isNewer('v0.1.5', '0.1.5')).toBe(false)
  expect(isNewer('0.1.4', '0.1.5')).toBe(false)
})

test('fetchWithRetry retries 429, 5xx, and network errors, and aborts on timeout', async () => {
  const originalFetch = globalThis.fetch
  try {
    let calls = 0
    globalThis.fetch = async () => {
      calls += 1
      if (calls === 1) return new Response('rate limited', { status: 429 })
      if (calls === 2) return new Response('server error', { status: 503 })
      if (calls === 3) throw new TypeError('network reset')
      return new Response('ok', { status: 200 })
    }
    const res = await fetchWithRetry('https://example.com/release', {}, { retries: 3, backoffMs: 1 })
    expect(res.status).toBe(200)
    expect(calls).toBe(4)

    calls = 0
    globalThis.fetch = async () => {
      calls += 1
      return new Response('not found', { status: 404 })
    }
    const notFound = await fetchWithRetry('https://example.com/404', {}, { retries: 3, backoffMs: 1 })
    expect(notFound.status).toBe(404)
    expect(calls).toBe(1)

    globalThis.fetch = (_url, init) =>
      new Promise((_resolve, reject) => {
        init?.signal?.addEventListener('abort', () => reject(init.signal.reason ?? new Error('aborted')))
      })
    await expect(fetchWithRetry('https://example.com/slow', {}, { timeoutMs: 20, retries: 0 })).rejects.toThrow(
      'timed out',
    )
  } finally {
    globalThis.fetch = originalFetch
  }
})

test('parseSha256 supports .sha256, GNU checksums.txt, and BSD format', () => {
  const hash = 'a'.repeat(64)
  const other = 'b'.repeat(64)
  expect(parseSha256(`${hash}\n`, 'App-arm64.dmg')).toBe(hash)
  expect(parseSha256(`${other}  App-x64.dmg\n${hash} *App-arm64.dmg\n`, 'App-arm64.dmg')).toBe(hash)
  expect(parseSha256(`SHA256 (App-arm64.dmg) = ${hash.toUpperCase()}\n`, 'App-arm64.dmg')).toBe(hash)
  expect(parseSha256(`${other}  App-x64.dmg\n`, 'App-arm64.dmg')).toBeUndefined()
})

test('ForkUpdater single-flight guard deduplicates concurrent checkForUpdates calls', async () => {
  const originalFetch = globalThis.fetch
  const updater = new ForkUpdater()
  let fetchCalls = 0
  try {
    globalThis.fetch = async () => {
      fetchCalls += 1
      await Bun.sleep(15)
      return new Response(JSON.stringify({ tag_name: 'v0.1.5', assets: [] }), { status: 200 })
    }
    await Promise.all([updater.checkForUpdates(), updater.checkForUpdates(), updater.checkForUpdates()])
    expect(fetchCalls).toBe(1)
  } finally {
    globalThis.fetch = originalFetch
  }
})

test('ForkUpdater rejects byte-count mismatch and cleans up partial download dir', async () => {
  const originalFetch = globalThis.fetch
  const updater = new ForkUpdater()
  const dmgName = `Jaz-${process.arch}.dmg`
  try {
    globalThis.fetch = async (url) => {
      if (String(url).includes('releases/latest')) {
        return new Response(
          JSON.stringify({
            tag_name: 'v0.2.0',
            assets: [{ name: dmgName, browser_download_url: 'https://example.com/app.dmg', size: 100 }],
          }),
          { status: 200 },
        )
      }
      return new Response(new Uint8Array([1, 2, 3, 4]), {
        status: 200,
        headers: { 'content-length': '100' },
      })
    }
    const errPromise = waitForEvent(updater, 'error')
    await updater.checkForUpdates()
    const err = await errPromise
    expect(err.message).toContain('incomplete: received 4 of 100 bytes')
    const leftover = (await readdir(tmpdir())).filter((n) => n.startsWith('dia-update-'))
    expect(leftover).toHaveLength(0)
  } finally {
    globalThis.fetch = originalFetch
  }
})

test('ForkUpdater verifies SHA-256 checksum and fails on mismatch', async () => {
  const originalFetch = globalThis.fetch
  const dmgName = `Jaz-${process.arch}.dmg`
  const payload = new Uint8Array([10, 20, 30, 40, 50])
  const validHash = createHash('sha256').update(payload).digest('hex')
  const wrongHash = '0'.repeat(64)

  try {
    // Mismatch case
    const badUpdater = new ForkUpdater()
    globalThis.fetch = async (url) => {
      const s = String(url)
      if (s.includes('releases/latest')) {
        return new Response(
          JSON.stringify({
            tag_name: 'v0.2.0',
            assets: [
              { name: dmgName, browser_download_url: 'https://example.com/app.dmg', size: payload.length },
              { name: `${dmgName}.sha256`, browser_download_url: 'https://example.com/app.dmg.sha256', size: 65 },
            ],
          }),
          { status: 200 },
        )
      }
      if (s.endsWith('.sha256')) return new Response(`${wrongHash}  ${dmgName}\n`, { status: 200 })
      return new Response(payload, { status: 200, headers: { 'content-length': String(payload.length) } })
    }
    const badErr = waitForEvent(badUpdater, 'error')
    await badUpdater.checkForUpdates()
    expect((await badErr).message).toContain('checksum mismatch')

    // Valid checksum case
    const goodUpdater = new ForkUpdater()
    globalThis.fetch = async (url) => {
      const s = String(url)
      if (s.includes('releases/latest')) {
        return new Response(
          JSON.stringify({
            tag_name: 'v0.2.0',
            assets: [
              { name: dmgName, browser_download_url: 'https://example.com/app.dmg', size: payload.length },
              { name: 'checksums.txt', browser_download_url: 'https://example.com/checksums.txt', size: 80 },
            ],
          }),
          { status: 200 },
        )
      }
      if (s.endsWith('checksums.txt')) return new Response(`${validHash}  ${dmgName}\n`, { status: 200 })
      return new Response(payload, { status: 200, headers: { 'content-length': String(payload.length) } })
    }
    const downloaded = waitForEvent(goodUpdater, 'update-downloaded')
    await goodUpdater.checkForUpdates()
    expect(await downloaded).toEqual({ version: '0.2.0' })
    const dirs = (await readdir(tmpdir())).filter((n) => n.startsWith('dia-update-'))
    expect(dirs).toHaveLength(1)
    const dmgStat = await stat(join(tmpdir(), dirs[0], 'update.dmg'))
    expect(dmgStat.size).toBe(payload.length)
    await cleanupStaleTempDirs()
  } finally {
    globalThis.fetch = originalFetch
  }
})

test('assertInstallTargetWritable rejects DMG, AppTranslocation, and read-only parent dirs', async () => {
  await expect(assertInstallTargetWritable('/Volumes/Jaz/Design Insaeit Agent.app')).rejects.toThrow('disk image')
  await expect(
    assertInstallTargetWritable('/private/var/folders/xx/AppTranslocation/1234/d/Design Insaeit Agent.app'),
  ).rejects.toThrow('translocated')

  const parent = await mkdtemp(join(tmpdir(), 'dia-ro-test-'))
  try {
    const bundle = join(parent, 'Design Insaeit Agent.app')
    await assertInstallTargetWritable(bundle)
    await chmod(parent, 0o555)
    await expect(assertInstallTargetWritable(bundle)).rejects.toThrow('Cannot write to')
  } finally {
    await chmod(parent, 0o755).catch(() => {})
    await rm(parent, { recursive: true, force: true })
  }
})

test('cleanupStaleTempDirs removes stale dia-update-* and dia-mount-* dirs except keepDir', async () => {
  const staleUpdate = await mkdtemp(join(tmpdir(), 'dia-update-'))
  const staleMount = await mkdtemp(join(tmpdir(), 'dia-mount-'))
  const activeUpdate = await mkdtemp(join(tmpdir(), 'dia-update-'))
  try {
    await cleanupStaleTempDirs(activeUpdate)
    await expect(stat(staleUpdate)).rejects.toThrow()
    await expect(stat(staleMount)).rejects.toThrow()
    const activeStat = await stat(activeUpdate)
    expect(activeStat.isDirectory()).toBe(true)
  } finally {
    await rm(activeUpdate, { recursive: true, force: true }).catch(() => {})
  }
})
