import { app } from 'electron'
import { execFile, spawn } from 'node:child_process'
import { createHash } from 'node:crypto'
import { EventEmitter } from 'node:events'
import { createReadStream, createWriteStream } from 'node:fs'
import { access, constants, mkdir, mkdtemp, readdir, rename, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { Readable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import type { ReadableStream as WebReadableStream } from 'node:stream/web'
import { promisify } from 'node:util'
import { dataRoot } from './dataRoot'

// ponytail: drop-in for the slice of electron-updater that updater.ts uses. Updates come from this
// fork's GitHub Releases only (never upstream Jaz). Squirrel.Mac refuses ad-hoc signed apps, so the
// downloaded DMG's app bundle is swapped in directly; switch back to electron-updater once builds
// carry a Developer ID signature.
const DEFAULT_RELEASES_URL = 'https://api.github.com/repos/vineeth-arch/di-coding-agent/releases/latest'
// Tests point this at a local fake GitHub API (ignored in a packaged app).
const releasesUrl = () => (app.isPackaged ? undefined : process.env.DI_UPDATE_RELEASES_URL) || DEFAULT_RELEASES_URL
const BUNDLE_ID = 'com.designinsaeit.dicoding'
const HEADERS = { 'user-agent': 'Mozilla/5.0 (Macintosh)', accept: 'application/vnd.github+json' }
const METADATA_TIMEOUT_MS = 15_000
const DOWNLOAD_TIMEOUT_MS = 5 * 60_000
const TEMP_PREFIXES = ['dia-update-', 'dia-mount-']
// Boundary for hdiutil/ditto/xattr/codesign so tests can fake the swap.
export const systemCommands = {
  run: promisify(execFile) as (cmd: string, args: string[]) => Promise<{ stdout: string }>,
  spawn: spawn as (cmd: string, args: string[], opts: { detached: boolean; stdio: 'ignore' }) => { unref(): void },
}
const run = (cmd: string, args: string[]) => systemCommands.run(cmd, args)
// ponytail: Electron's fs treats app.asar as an archive, so fs.rm on an app bundle stops at it (ENOTEMPTY)
// and leaves a broken half-bundle. Anything that may hold an .app is removed with /bin/rm instead.
const removeTree = (path: string) => run('/bin/rm', ['-rf', path]).then(() => undefined)

type ReleaseAsset = { name: string; browser_download_url: string; size: number }
type Release = { tag_name?: string; draft?: boolean; prerelease?: boolean; assets?: ReleaseAsset[] }

export type FetchRetryOptions = {
  timeoutMs?: number
  retries?: number
  backoffMs?: number
}

function isRetryableStatus(status: number): boolean {
  return status === 429 || (status >= 500 && status < 600)
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolvePromise) => setTimeout(resolvePromise, ms))
}

export async function fetchWithRetry(
  url: string,
  init: RequestInit = {},
  options: FetchRetryOptions = {},
): Promise<Response> {
  const timeoutMs = options.timeoutMs ?? METADATA_TIMEOUT_MS
  const retries = options.retries ?? 2
  const backoffMs = options.backoffMs ?? 500
  let lastError: unknown

  for (let attempt = 0; attempt <= retries; attempt++) {
    if (init.signal?.aborted) {
      throw init.signal.reason instanceof Error ? init.signal.reason : new Error('Request aborted')
    }
    const controller = new AbortController()
    const timer = setTimeout(
      () => controller.abort(new Error(`Request timed out after ${timeoutMs}ms`)),
      timeoutMs,
    )
    const onExternalAbort = () => controller.abort(init.signal?.reason)
    init.signal?.addEventListener('abort', onExternalAbort, { once: true })

    try {
      const res = await fetch(url, { ...init, signal: controller.signal })
      if (!isRetryableStatus(res.status) || attempt === retries) {
        return res
      }
      await res.body?.cancel().catch(() => {})
      lastError = new Error(`HTTP ${res.status}`)
    } catch (err) {
      lastError = err
      if (init.signal?.aborted || attempt === retries) {
        throw err
      }
    } finally {
      clearTimeout(timer)
      init.signal?.removeEventListener('abort', onExternalAbort)
    }

    await sleep(backoffMs * 2 ** attempt)
  }

  throw lastError instanceof Error ? lastError : new Error(String(lastError))
}

export function parseSha256(text: string, assetName: string): string | undefined {
  const lines = text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)

  for (const line of lines) {
    // Matches "<hash>  <file>", "<hash> *<file>", or "SHA256 (<file>) = <hash>"
    const bsd = line.match(/^SHA256\s*\((.+)\)\s*=\s*([a-fA-F0-9]{64})$/)
    if (bsd && bsd[1].trim() === assetName) return bsd[2].toLowerCase()

    const gnu = line.match(/^([a-fA-F0-9]{64})\s+[*]?(.+)$/)
    if (gnu && gnu[2].trim() === assetName) return gnu[1].toLowerCase()
  }

  if (lines.length === 1) {
    const bare = lines[0].match(/^([a-fA-F0-9]{64})$/)
    if (bare) return bare[1].toLowerCase()
  }

  return undefined
}

async function sha256File(filePath: string): Promise<string> {
  const hash = createHash('sha256')
  for await (const chunk of createReadStream(filePath)) {
    hash.update(chunk)
  }
  return hash.digest('hex')
}

export async function cleanupStaleTempDirs(keepDir?: string): Promise<void> {
  try {
    const entries = await readdir(tmpdir())
    await Promise.all(
      entries
        .filter((name) => TEMP_PREFIXES.some((prefix) => name.startsWith(prefix)))
        .map((name) => join(tmpdir(), name))
        .filter((fullPath) => fullPath !== keepDir)
        .map((fullPath) => removeTree(fullPath).catch(() => {})),
    )
  } catch {
    // Best-effort cleanup; never block updates
  }
}

export async function assertInstallTargetWritable(target: string): Promise<void> {
  if (!target.endsWith('.app')) throw new Error(`Cannot locate the app bundle: ${target}`)
  if (target.startsWith('/Volumes/')) {
    throw new Error('Move the app to Applications before updating (cannot update while running from a disk image).')
  }
  if (target.includes('/AppTranslocation/')) {
    throw new Error('Move the app to Applications before updating (app is running from a translocated path).')
  }
  try {
    await access(dirname(target), constants.W_OK)
  } catch {
    throw new Error(
      `Cannot write to ${dirname(target)}. Move the app to a writable folder such as ~/Applications or update with administrator permissions.`,
    )
  }
}

export function isNewer(latest: string, current: string): boolean {
  const parse = (v: string) => v.replace(/^v/, '').split('-')[0].split('.').map((n) => Number(n) || 0)
  const a = parse(latest)
  const b = parse(current)
  for (let i = 0; i < 3; i++) if ((a[i] ?? 0) !== (b[i] ?? 0)) return (a[i] ?? 0) > (b[i] ?? 0)
  return false
}

const shQuote = (value: string): string => `'${value.replace(/'/g, `'\\''`)}'`

type RollbackTiming = { wait: number; limit: number; fresh: number; poll: number; grace: number }
// Seconds: how long the new version has to become healthy, the most a database upgrade can stretch that,
// how old the backend's .migrating file may be, and how long the app gets after the upgrade ends.
const ROLLBACK_TIMING: RollbackTiming = { wait: 90, limit: 15 * 60, fresh: 30, poll: 5, grace: 90 }

// Run detached by install(): if the new version never marks itself healthy (which deletes `.pending`),
// stop it, put the old bundle back and, if it had upgraded the databases, their backup too.
export function rollbackScript(target: string, data: string, began: number, timing = ROLLBACK_TIMING): string {
  const processes = `^${`${target}/Contents/`.replace(/[.[\]{}()*+?^$|\\]/g, '\\$&')}`
  return `T=${shQuote(target)}; D=${shQuote(data)}; P=${shQuote(processes)}
start=$(date +%s); deadline=$((start + ${timing.wait})); cap=$((start + ${timing.limit}))
while [ -e "$T.old/.pending" ]; do
  now=$(date +%s)
  if seen=$(stat -f %m "$D/backups/db/.migrating" 2>/dev/null) && [ $((now - seen)) -lt ${timing.fresh} ]; then
    [ $((now + ${timing.grace})) -gt $deadline ] && deadline=$((now + ${timing.grace}))
  fi
  [ $deadline -gt $cap ] && deadline=$cap
  [ $now -ge $deadline ] && break
  sleep ${timing.poll}
done

restore() {
  B="$D/backups/db/latest.json"
  dir=$(plutil -extract dir raw -o - "$B") && at=$(plutil -extract created_at raw -o - "$B") || return
  at=$(printf %s "$at" | sed -E 's/\\.[0-9]+//; s/Z$/+0000/; s/([+-][0-9]{2}):([0-9]{2})$/\\1\\2/')
  at=$(date -j -f %Y-%m-%dT%H:%M:%S%z "$at" +%s) && [ "$at" -ge ${began} ] || return
  [ -s "$dir/jaz.sqlite" ] || return
  files=jaz.sqlite; [ -e "$dir/jazmem.sqlite" ] && files="$files jazmem.sqlite"
  for n in $files; do cp "$dir/$n" "$D/$n.restore" || return; done
  # Each step leaves a usable database behind if this stops halfway.
  for n in $files; do
    rm -f "$D/$n.failed-update" "$D/$n.failed-update-wal"
    ln "$D/$n" "$D/$n.failed-update"
    mv -f "$D/$n-wal" "$D/$n.failed-update-wal"
    rm -f "$D/$n-shm"
    mv -f "$D/$n.restore" "$D/$n"
  done
}

if [ -e "$T.old/.pending" ] && [ -e "$T.old/Contents/Info.plist" ]; then
  pkill -TERM -f "$P"
  n=0; while pgrep -f "$P" >/dev/null && [ $n -lt 20 ]; do sleep 1; n=$((n + 1)); done
  pkill -KILL -f "$P"
  rm -rf "$T.failed"; mv "$T" "$T.failed" && mv "$T.old" "$T" && { restore; open "$T"; }
fi`
}

// The new version calls this once its window loaded and the backend answered: drop the backup and cancel
// the rollback. It refuses to run unless the current bundle is intact, so it can never delete the only app.
export async function finalizePreviousUpdate(): Promise<void> {
  const target = resolve(dirname(app.getPath('exe')), '..', '..')
  if (!target.endsWith('.app')) return
  const intact = await access(join(target, 'Contents', 'Info.plist')).then(
    () => true,
    () => false,
  )
  if (!intact) return
  const old = `${target}.old`
  await rm(join(old, '.pending'), { force: true }).catch(() => {}) // cancel the rollback before anything else
  await removeTree(old).catch(() => {})
}

export class ForkUpdater extends EventEmitter {
  autoDownload = true
  autoInstallOnAppQuit = false
  autoRunAppAfterInstall = true
  private dmg?: string
  private staged?: string
  private fetched?: string
  private checking?: Promise<null>
  private downloading?: Promise<void>

  checkForUpdates(): Promise<null> {
    if (this.checking) return this.checking
    this.checking = this.runCheck().finally(() => {
      this.checking = undefined
    })
    return this.checking
  }

  private async runCheck(): Promise<null> {
    await cleanupStaleTempDirs(this.dmg ? dirname(this.dmg) : undefined)
    if (process.platform !== 'darwin') {
      this.emit('update-not-available')
      return null
    }
    const res = await fetchWithRetry(releasesUrl(), { headers: HEADERS }, { timeoutMs: METADATA_TIMEOUT_MS, retries: 2 })
    if (res.status === 404) {
      this.emit('update-not-available') // no releases published yet
      return null
    }
    if (!res.ok) throw new Error(`Update check failed: HTTP ${res.status}`)
    const body = (await res.json()) as Release | Release[]
    // Drafts and prereleases never count; the list form lets a test API serve several releases.
    const release = (Array.isArray(body) ? body : [body])
      .filter((r) => r && !r.draft && !r.prerelease && /^v?\d+\.\d+\.\d+$/.test(r.tag_name ?? ''))
      .sort((a, b) => (isNewer(a.tag_name!, b.tag_name!) ? -1 : isNewer(b.tag_name!, a.tag_name!) ? 1 : 0))[0]
    const version = (release?.tag_name ?? '').replace(/^v/, '')
    if (!release || !isNewer(version, app.getVersion())) {
      this.emit('update-not-available')
      return null
    }
    const assets = release.assets ?? []
    const dmgName = `Design-Insaeit-Agent-${version}-${process.arch}.dmg`
    const asset = assets.find((a) => a.name === dmgName)
    if (!asset) {
      this.emit('error', new Error(`Release ${version} has no ${dmgName} to install.`))
      return null
    }
    const checksumAsset =
      assets.find((a) => a.name === 'SHA256SUMS') ??
      assets.find((a) => a.name === 'checksums.txt') ??
      assets.find((a) => a.name === `${asset.name}.sha256`)
    if (!checksumAsset) {
      this.emit('error', new Error(`Release ${version} has no SHA256SUMS; refusing an unverified update.`))
      return null
    }
    this.emit('update-available', { version })
    if (this.fetched === version && this.dmg) {
      this.emit('update-downloaded', { version })
      return null
    }
    void this.download(asset.browser_download_url, asset.size, version, asset.name, checksumAsset.browser_download_url).catch(
      (err: unknown) => this.emit('error', err),
    )
    return null
  }

  private download(
    url: string,
    size: number,
    version: string,
    assetName: string,
    checksumUrl: string,
  ): Promise<void> {
    if (this.downloading) return this.downloading
    this.downloading = this.runDownload(url, size, version, assetName, checksumUrl).finally(() => {
      this.downloading = undefined
    })
    return this.downloading
  }

  private async runDownload(
    url: string,
    size: number,
    version: string,
    assetName: string,
    checksumUrl: string,
  ): Promise<void> {
    const res = await fetchWithRetry(
      url,
      { headers: { 'user-agent': HEADERS['user-agent'] } },
      { timeoutMs: DOWNLOAD_TIMEOUT_MS, retries: 2 },
    )
    if (!res.ok || !res.body) throw new Error(`Update download failed: HTTP ${res.status}`)
    const total = Number(res.headers.get('content-length')) || size || 0
    const dir = await mkdtemp(join(tmpdir(), 'dia-update-'))
    const part = join(dir, 'update.dmg.part')
    const file = join(dir, 'update.dmg')
    try {
      const body = Readable.fromWeb(res.body as WebReadableStream<Uint8Array>)
      let received = 0
      let last = -1
      body.on('data', (chunk: Buffer) => {
        received += chunk.length
        const percent = total ? Math.floor((received / total) * 100) : 0
        if (percent !== last) {
          last = percent
          this.emit('download-progress', { percent })
        }
      })
      await pipeline(body, createWriteStream(part))
      if (total > 0 && received !== total) {
        throw new Error(`Update download incomplete: received ${received} of ${total} bytes`)
      }
      const csRes = await fetchWithRetry(
        checksumUrl,
        { headers: { 'user-agent': HEADERS['user-agent'] } },
        { timeoutMs: METADATA_TIMEOUT_MS, retries: 2 },
      )
      if (!csRes.ok) throw new Error(`SHA256SUMS checksum download failed: HTTP ${csRes.status}`)
      const expected = parseSha256(await csRes.text(), assetName)
      if (!expected) throw new Error(`Update has no checksum entry for ${assetName}; refusing it.`)
      const actual = await sha256File(part)
      if (actual !== expected) {
        throw new Error(`Update checksum mismatch: expected ${expected}, got ${actual}`)
      }
      await rename(part, file)
      this.staged = await this.stageVerified(file, dir)
      this.dmg = file
      this.fetched = version
      this.emit('update-downloaded', { version })
    } catch (err) {
      await removeTree(dir).catch(() => {})
      throw err
    }
  }

  // Mount the DMG, check bundle id, strip quarantine and verify the signature, leaving a verified copy
  // in the update dir. Nothing touches the installed app or the backend until this has passed.
  private async stageVerified(file: string, dir: string): Promise<string> {
    const mount = await mkdtemp(join(tmpdir(), 'dia-mount-'))
    try {
      await run('/usr/bin/hdiutil', ['attach', '-nobrowse', '-readonly', '-mountpoint', mount, file])
      const name = (await readdir(mount)).find((n) => n.endsWith('.app'))
      if (!name) throw new Error('Update image contains no app')
      const source = join(mount, name)
      const { stdout } = await run('/usr/bin/defaults', ['read', join(source, 'Contents', 'Info'), 'CFBundleIdentifier'])
      if (stdout.trim() !== BUNDLE_ID) throw new Error(`Update is not ${BUNDLE_ID}`)
      await mkdir(join(dir, 'staged'))
      const staged = join(dir, 'staged', name)
      await run('/usr/bin/ditto', [source, staged])
      await run('/usr/bin/xattr', ['-dr', 'com.apple.quarantine', staged]).catch(() => {})
      await run('/usr/bin/codesign', ['--verify', '--deep', '--strict', staged])
      return staged
    } finally {
      await run('/usr/bin/hdiutil', ['detach', mount, '-force']).catch(() => {})
      await rm(mount, { recursive: true, force: true }).catch(() => {})
    }
  }

  async confirmHealthy(): Promise<void> {
    await finalizePreviousUpdate()
  }

  quitAndInstall(): void {
    void this.install().catch((err: unknown) => this.emit('error', err))
  }

  async install(): Promise<void> {
    if (!this.dmg || !this.staged) throw new Error('No downloaded update')
    const target = resolve(dirname(app.getPath('exe')), '..', '..') // …/Design Insaeit Agent.app
    await assertInstallTargetWritable(target)
    const copy = `${target}.update`
    const old = `${target}.old`
    const began = Math.floor(Date.now() / 1000)
    try {
      await removeTree(copy)
      await removeTree(old)
      if (await access(old).then(() => true, () => false)) throw new Error(`Could not remove old backup ${old}`)
      await run('/usr/bin/ditto', [this.staged, copy]) // same volume as the target, so the swap is a rename
      await rename(target, old)
      try {
        await rename(copy, target)
      } catch (err) {
        await rename(old, target) // keep the running version in place
        throw err
      }
      // `old` stays as the backup; the watchdog restores it unless the new version calls confirmHealthy().
      await writeFile(join(old, '.pending'), '').catch(() => {})
      try {
        systemCommands.spawn('/bin/sh', ['-c', rollbackScript(target, dataRoot(), began)], { detached: true, stdio: 'ignore' }).unref()
      } catch {
        // no watchdog: the backup is still on disk for a manual restore
      }
      await removeTree(dirname(this.dmg)).catch(() => {})
      this.dmg = undefined
      this.staged = undefined
      this.fetched = undefined
    } catch (err) {
      await removeTree(copy).catch(() => {})
      throw err
    }
    app.relaunch()
    app.exit(0)
  }
}

export const autoUpdater = new ForkUpdater()
