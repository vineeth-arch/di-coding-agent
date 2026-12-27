/* global Bun */
import { expect, mock, test } from 'bun:test'
import { createHash } from 'node:crypto'
import { chmod, cp, mkdir, mkdtemp, readdir, readFile, rm, stat, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const appCalls = { relaunch: 0, exit: 0 }
const mockApp = { isPackaged: false }
let mockExePath = join(tmpdir(), 'dia-nonexistent', 'Design Insaeit Agent.app', 'Contents', 'MacOS', 'Design Insaeit Agent')
mock.module('electron', () => ({
  // Superset of what other main-process test files import: Bun shares module mocks across files.
  BrowserWindow: class {},
  ipcMain: { handle() {}, on() {}, removeHandler() {} },
  app: {
    get isPackaged() {
      return mockApp.isPackaged
    },
    getVersion: () => '0.1.5',
    getPath: () => mockExePath,
    relaunch: () => {
      appCalls.relaunch += 1
    },
    exit: () => {
      appCalls.exit += 1
    },
  },
}))
const {
  ForkUpdater,
  assertInstallTargetWritable,
  cleanupStaleTempDirs,
  fetchWithRetry,
  isNewer,
  finalizePreviousUpdate,
  parseSha256,
  rollbackScript,
  systemCommands,
} = await import('./forkUpdater')
const realRun = systemCommands.run
const realSpawn = systemCommands.spawn

// Fakes hdiutil/defaults/ditto/xattr/codesign. codesign must be asked for --deep --strict.
function installFakeSystem({ failCodesign = false, failRm = false } = {}) {
  const calls = []
  systemCommands.run = async (cmd, args) => {
    calls.push([cmd.split('/').pop(), ...args])
    if (cmd.endsWith('hdiutil') && args[0] === 'attach') {
      const mount = args[args.indexOf('-mountpoint') + 1]
      await mkdir(join(mount, 'Design Insaeit Agent.app', 'Contents', 'MacOS'), { recursive: true })
      await writeFile(join(mount, 'Design Insaeit Agent.app', 'Contents', 'MacOS', 'Design Insaeit Agent'), 'new')
      await writeFile(join(mount, 'Design Insaeit Agent.app', 'Contents', 'Info.plist'), 'plist')
    }
    if (cmd === '/bin/rm') {
      if (failRm) throw new Error('rm failed')
      await rm(args[args.length - 1], { recursive: true, force: true })
    }
    if (cmd.endsWith('defaults')) return { stdout: 'com.designinsaeit.dicoding\n', stderr: '' }
    if (cmd.endsWith('ditto')) await cp(args[0], args[1], { recursive: true })
    if (cmd.endsWith('codesign')) {
      if (!args.includes('--deep') || !args.includes('--strict')) throw new Error('codesign needs --deep --strict')
      if (failCodesign) throw new Error('invalid signature')
    }
    return { stdout: '', stderr: '' }
  }
  const spawned = []
  systemCommands.spawn = (cmd, args, opts) => {
    spawned.push({ cmd, args, opts })
    return { unref() {} }
  }
  return {
    calls,
    spawned,
    restore() {
      systemCommands.run = realRun
      systemCommands.spawn = realSpawn
    },
  }
}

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
  const dmgName = `Design-Insaeit-Agent-0.2.0-${process.arch}.dmg`
  try {
    globalThis.fetch = async (url) => {
      if (String(url).includes('releases/latest')) {
        return new Response(
          JSON.stringify({
            tag_name: 'v0.2.0',
            assets: [
              { name: dmgName, browser_download_url: 'https://example.com/app.dmg', size: 100 },
              { name: 'SHA256SUMS', browser_download_url: 'https://example.com/SHA256SUMS', size: 80 },
            ],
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
  const dmgName = `Design-Insaeit-Agent-0.2.0-${process.arch}.dmg`
  const payload = new Uint8Array([10, 20, 30, 40, 50])
  const validHash = createHash('sha256').update(payload).digest('hex')
  const wrongHash = '0'.repeat(64)
  let fake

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
    fake = installFakeSystem()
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
    fake?.restore()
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

// ---- end-to-end against a local fake GitHub API -------------------------------------------------

const DMG = `Design-Insaeit-Agent-9.9.9-${process.arch}.dmg`
const dmgBytes = new TextEncoder().encode('fake dmg payload')
const dmgHash = createHash('sha256').update(dmgBytes).digest('hex')

function fakeGithub({ release, sums, dmg = dmgBytes }) {
  const hits = []
  const server = Bun.serve({
    port: 0,
    fetch(req) {
      const path = new URL(req.url).pathname
      hits.push(path)
      if (path === '/releases/latest') {
        const base = `http://localhost:${server.port}`
        const withUrls = (r) => ({
          ...r,
          assets: (r.assets ?? []).map((a) => ({ ...a, browser_download_url: `${base}/dl/${a.name}` })),
        })
        return Response.json(Array.isArray(release) ? release.map(withUrls) : withUrls(release))
      }
      if (path === '/dl/SHA256SUMS') return sums === undefined ? new Response('no', { status: 404 }) : new Response(sums)
      if (path === `/dl/${DMG}`) return new Response(dmg, { headers: { 'content-length': String(dmg.length) } })
      return new Response('not found', { status: 404 })
    },
  })
  return { server, hits, url: `http://localhost:${server.port}/releases/latest` }
}

const goodRelease = (extra = {}) => ({
  tag_name: 'v9.9.9',
  draft: false,
  prerelease: false,
  assets: [
    { name: DMG, size: dmgBytes.length },
    { name: 'SHA256SUMS', size: 100 },
  ],
  ...extra,
})

async function withFake(opts, fn, sys = {}) {
  const fake = fakeGithub(opts)
  const system = installFakeSystem(sys)
  fake.system = system
  process.env.DI_UPDATE_RELEASES_URL = fake.url
  try {
    await fn(fake)
  } finally {
    system.restore()
    delete process.env.DI_UPDATE_RELEASES_URL
    fake.server.stop(true)
    await cleanupStaleTempDirs()
  }
}

test('e2e: newer release is detected, SHA256SUMS verified, update downloaded', async () => {
  await withFake({ release: goodRelease(), sums: `${dmgHash}  ${DMG}\n` }, async () => {
    const updater = new ForkUpdater()
    const available = waitForEvent(updater, 'update-available')
    const downloaded = waitForEvent(updater, 'update-downloaded')
    await updater.checkForUpdates()
    expect(await available).toEqual({ version: '9.9.9' })
    expect(await downloaded).toEqual({ version: '9.9.9' })
  })
})

test('e2e: SHA mismatch, missing SHA256SUMS and missing entry are all refused with nothing downloaded', async () => {
  const cases = [
    [`${'0'.repeat(64)}  ${DMG}\n`, 'checksum mismatch'],
    [`${dmgHash}  some-other-file.dmg\n${dmgHash}  x\n`, 'no checksum entry'],
    [undefined, 'checksum'],
  ]
  for (const [sums, message] of cases) {
    await withFake({ release: goodRelease(), sums }, async () => {
      const updater = new ForkUpdater()
      const err = waitForEvent(updater, 'error')
      await updater.checkForUpdates()
      expect((await err).message).toContain(message)
      expect(updater.dmg).toBeUndefined()
      expect((await readdir(tmpdir())).filter((n) => n.startsWith('dia-update-'))).toHaveLength(0)
    })
  }
  // no SHA256SUMS asset listed at all
  await withFake({ release: goodRelease({ assets: [{ name: DMG, size: dmgBytes.length }] }), sums: '' }, async () => {
    const updater = new ForkUpdater()
    const err = waitForEvent(updater, 'error')
    await updater.checkForUpdates()
    expect((await err).message).toContain('SHA256SUMS')
  })
})

test('e2e: drafts, prereleases and non-newer or no-arm64 releases are ignored', async () => {
  const ignored = [
    goodRelease({ draft: true }),
    goodRelease({ prerelease: true }),
    goodRelease({ tag_name: 'v9.9.9-beta.1' }),
    goodRelease({ tag_name: 'v0.1.5' }),
  ]
  for (const release of ignored) {
    await withFake({ release, sums: `${dmgHash}  ${DMG}\n` }, async (fake) => {
      const updater = new ForkUpdater()
      const none = waitForEvent(updater, 'update-not-available')
      await updater.checkForUpdates()
      await none
      expect(fake.hits.some((h) => h.startsWith('/dl/'))).toBe(false)
    })
  }
  // a list response: skips draft/prerelease entries and picks the highest stable release
  const list = [
    goodRelease({ tag_name: 'v10.0.0', draft: true }),
    goodRelease({ tag_name: 'v10.0.0-rc.1', prerelease: true }),
    goodRelease(),
  ]
  await withFake({ release: list, sums: `${dmgHash}  ${DMG}\n` }, async () => {
    const updater = new ForkUpdater()
    const available = waitForEvent(updater, 'update-available')
    const downloaded = waitForEvent(updater, 'update-downloaded')
    await updater.checkForUpdates()
    expect(await available).toEqual({ version: '9.9.9' })
    await downloaded
  })
})

test('e2e: newer release without an arm64 DMG reports an error, network failure rejects the check', async () => {
  await withFake({ release: goodRelease({ assets: [{ name: 'App-x64.dmg', size: 1 }] }), sums: '' }, async () => {
    const updater = new ForkUpdater()
    const err = waitForEvent(updater, 'error')
    await updater.checkForUpdates()
    expect((await err).message).toContain('arm64')
  })

  const fake = fakeGithub({ release: goodRelease(), sums: '' })
  process.env.DI_UPDATE_RELEASES_URL = fake.url
  fake.server.stop(true) // nothing listens any more
  try {
    await expect(new ForkUpdater().checkForUpdates()).rejects.toThrow()
  } finally {
    delete process.env.DI_UPDATE_RELEASES_URL
  }
})

async function makeTarget() {
  const root = await mkdtemp(join(tmpdir(), 'dia-e2e-install-'))
  const target = join(root, 'Design Insaeit Agent.app')
  await mkdir(join(target, 'Contents', 'MacOS'), { recursive: true })
  await writeFile(join(target, 'Contents', 'MacOS', 'Design Insaeit Agent'), 'old')
  await writeFile(join(target, 'Contents', 'Info.plist'), 'plist')
  mockExePath = join(target, 'Contents', 'MacOS', 'Design Insaeit Agent')
  return { root, target }
}

async function downloadedUpdater() {
  const updater = new ForkUpdater()
  const downloaded = waitForEvent(updater, 'update-downloaded')
  await updater.checkForUpdates()
  await downloaded
  return updater
}

test('e2e: download verifies the bundle, install swaps it, quarantine is stripped, backup stays until healthy', async () => {
  const { root, target } = await makeTarget()
  appCalls.relaunch = 0
  try {
    await withFake({ release: goodRelease(), sums: `${dmgHash}  ${DMG}\n` }, async (fake) => {
      const updater = await downloadedUpdater()
      // verification already happened at download time, before anything touches the app
      const calls = fake.system.calls
      expect(calls.some((c) => c[0] === 'xattr' && c.includes('com.apple.quarantine'))).toBe(true)
      expect(calls.some((c) => c[0] === 'codesign' && c.includes('--deep') && c.includes('--strict'))).toBe(true)
      expect(await readFile(join(target, 'Contents', 'MacOS', 'Design Insaeit Agent'), 'utf8')).toBe('old')

      await updater.install()
      expect(await readFile(join(target, 'Contents', 'MacOS', 'Design Insaeit Agent'), 'utf8')).toBe('new')
      expect(await readFile(join(`${target}.old`, 'Contents', 'MacOS', 'Design Insaeit Agent'), 'utf8')).toBe('old')
      expect((await stat(join(`${target}.old`, '.pending'))).isFile()).toBe(true)
      expect(appCalls.relaunch).toBe(1)

      // a detached watchdog is armed with the quoted rollback script
      expect(fake.system.spawned).toHaveLength(1)
      const { cmd, args, opts } = fake.system.spawned[0]
      expect(cmd).toBe('/bin/sh')
      expect(args[0]).toBe('-c')
      expect(args[1]).toStartWith(`T='${target}'; D=`)
      expect(opts).toMatchObject({ detached: true, stdio: 'ignore' })

      // the backup (and so the rollback) is only released by the healthy signal
      await stat(`${target}.old`)
      await updater.confirmHealthy()
      await expect(stat(`${target}.old`)).rejects.toThrow()
    })
  } finally {
    await rm(root, { recursive: true, force: true })
  }
})

test('e2e: a bundle that fails codesign is refused at download, before any install or backend stop', async () => {
  const { root, target } = await makeTarget()
  appCalls.relaunch = 0
  try {
    await withFake(
      { release: goodRelease(), sums: `${dmgHash}  ${DMG}\n` },
      async () => {
        const updater = new ForkUpdater()
        const err = waitForEvent(updater, 'error')
        await updater.checkForUpdates()
        expect((await err).message).toContain('invalid signature')
        expect(updater.dmg).toBeUndefined()
        await expect(updater.install()).rejects.toThrow('No downloaded update')
      },
      { failCodesign: true },
    )
    expect(await readFile(join(target, 'Contents', 'MacOS', 'Design Insaeit Agent'), 'utf8')).toBe('old')
    await expect(stat(`${target}.old`)).rejects.toThrow()
    expect(appCalls.relaunch).toBe(0)
  } finally {
    await rm(root, { recursive: true, force: true })
  }
})

test('rollbackScript quotes every path and restores the old bundle only while .pending exists', () => {
  const script = rollbackScript("/tmp/it's here/Design Insaeit Agent.app", '/tmp/data', 0)
  expect(script).toContain(`T='/tmp/it'\\''s here/Design Insaeit Agent.app'`)
  expect(script).toContain('start + 90')
  expect(script).toContain('[ -e "$T.old/.pending" ]')
  expect(script).toContain('mv "$T" "$T.failed" && mv "$T.old" "$T" && { restore; open "$T"; }')
})

test('finalizePreviousUpdate never deletes the backup unless the current bundle is intact', async () => {
  const root = await mkdtemp(join(tmpdir(), 'dia-finalize-'))
  const target = join(root, 'Design Insaeit Agent.app')
  try {
    await mkdir(join(`${target}.old`, 'Contents'), { recursive: true })
    await writeFile(join(`${target}.old`, '.pending'), '')
    mockExePath = join(target, 'Contents', 'MacOS', 'Design Insaeit Agent')
    await finalizePreviousUpdate() // target has no Info.plist: the backup is the only bundle
    await stat(`${target}.old`)
    await mkdir(join(target, 'Contents'), { recursive: true })
    await writeFile(join(target, 'Contents', 'Info.plist'), 'plist')
    await finalizePreviousUpdate()
    await expect(stat(`${target}.old`)).rejects.toThrow()
  } finally {
    await rm(root, { recursive: true, force: true })
  }
})

test('DI_UPDATE_RELEASES_URL is ignored in a packaged app', async () => {
  const originalFetch = globalThis.fetch
  const urls = []
  globalThis.fetch = async (url) => {
    urls.push(String(url))
    return new Response('{}', { status: 404 })
  }
  process.env.DI_UPDATE_RELEASES_URL = 'http://localhost:1/releases/latest'
  mockApp.isPackaged = true
  try {
    await new ForkUpdater().checkForUpdates()
    expect(urls).toEqual(['https://api.github.com/repos/vineeth-arch/di-coding-agent/releases/latest'])
  } finally {
    mockApp.isPackaged = false
    delete process.env.DI_UPDATE_RELEASES_URL
    globalThis.fetch = originalFetch
  }
})

test('e2e: only the exact Design-Insaeit-Agent-<version>-<arch>.dmg asset is accepted', async () => {
  const release = goodRelease({
    assets: [
      { name: `Other-9.9.9-${process.arch}.dmg`, size: 1 },
      { name: 'SHA256SUMS', size: 1 },
    ],
  })
  await withFake({ release, sums: '' }, async () => {
    const updater = new ForkUpdater()
    const err = waitForEvent(updater, 'error')
    await updater.checkForUpdates()
    expect((await err).message).toContain(DMG)
  })
})

// Electron's fs treats app.asar as an archive: fs.rm on a bundle stops at it (ENOTEMPTY) and leaves
// Contents/Resources/app.asar behind. Bundles must be removed with /bin/rm, never fs.rm.
test('e2e: a half-deleted backup left by an older updater does not block the next install', async () => {
  const { root, target } = await makeTarget()
  appCalls.relaunch = 0
  try {
    await mkdir(join(`${target}.old`, 'Contents', 'Resources'), { recursive: true })
    await writeFile(join(`${target}.old`, 'Contents', 'Resources', 'app.asar'), 'remnant')
    await withFake({ release: goodRelease(), sums: `${dmgHash}  ${DMG}\n` }, async (fake) => {
      const updater = await downloadedUpdater()
      await updater.install()
      expect(fake.system.calls).toContainEqual(['rm', '-rf', `${target}.old`])
      expect(await readFile(join(target, 'Contents', 'MacOS', 'Design Insaeit Agent'), 'utf8')).toBe('new')
      expect(await readFile(join(`${target}.old`, 'Contents', 'MacOS', 'Design Insaeit Agent'), 'utf8')).toBe('old')
      await updater.confirmHealthy()
      expect(fake.system.calls).toContainEqual(['rm', '-rf', `${target}.old`])
      await expect(stat(`${target}.old`)).rejects.toThrow()
    })
  } finally {
    await rm(root, { recursive: true, force: true })
  }
})

test('rollbackScript never restores an incomplete backup', () => {
  const script = rollbackScript('/Applications/Design Insaeit Agent.app', '/tmp/data', 0)
  expect(script).toContain('[ -e "$T.old/.pending" ] && [ -e "$T.old/Contents/Info.plist" ]')
})

test('finalizePreviousUpdate cancels the rollback even when removing the backup fails', async () => {
  const root = await mkdtemp(join(tmpdir(), 'dia-finalize-'))
  const target = join(root, 'Design Insaeit Agent.app')
  const fake = installFakeSystem({ failRm: true })
  try {
    await mkdir(join(target, 'Contents'), { recursive: true })
    await writeFile(join(target, 'Contents', 'Info.plist'), 'plist')
    await mkdir(join(`${target}.old`, 'Contents'), { recursive: true })
    await writeFile(join(`${target}.old`, '.pending'), '')
    mockExePath = join(target, 'Contents', 'MacOS', 'Design Insaeit Agent')
    await finalizePreviousUpdate()
    await expect(stat(join(`${target}.old`, '.pending'))).rejects.toThrow()
  } finally {
    fake.restore()
    await rm(root, { recursive: true, force: true })
  }
})
