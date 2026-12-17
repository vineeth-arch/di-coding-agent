import { app } from 'electron'
import { execFile } from 'node:child_process'
import { EventEmitter } from 'node:events'
import { createWriteStream } from 'node:fs'
import { mkdtemp, readdir, rename, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { Readable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import type { ReadableStream as WebReadableStream } from 'node:stream/web'
import { promisify } from 'node:util'

// ponytail: drop-in for the slice of electron-updater that updater.ts uses. Updates come from this
// fork's GitHub Releases only (never upstream Jaz). Squirrel.Mac refuses ad-hoc signed apps, so the
// downloaded DMG's app bundle is swapped in directly; switch back to electron-updater once builds
// carry a Developer ID signature.
const RELEASES_URL = 'https://api.github.com/repos/vineeth-arch/di-coding-agent/releases/latest'
const BUNDLE_ID = 'com.designinsaeit.dicoding'
const HEADERS = { 'user-agent': 'Mozilla/5.0 (Macintosh)', accept: 'application/vnd.github+json' }
const run = promisify(execFile)

type Release = { tag_name?: string; assets?: { name: string; browser_download_url: string; size: number }[] }

export function isNewer(latest: string, current: string): boolean {
  const parse = (v: string) => v.replace(/^v/, '').split('-')[0].split('.').map((n) => Number(n) || 0)
  const a = parse(latest)
  const b = parse(current)
  for (let i = 0; i < 3; i++) if ((a[i] ?? 0) !== (b[i] ?? 0)) return (a[i] ?? 0) > (b[i] ?? 0)
  return false
}

class ForkUpdater extends EventEmitter {
  autoDownload = true
  autoInstallOnAppQuit = false
  autoRunAppAfterInstall = true
  private dmg?: string
  private fetched?: string

  async checkForUpdates(): Promise<null> {
    if (process.platform !== 'darwin') {
      this.emit('update-not-available')
      return null
    }
    const res = await fetch(RELEASES_URL, { headers: HEADERS })
    if (res.status === 404) {
      this.emit('update-not-available') // no releases published yet
      return null
    }
    if (!res.ok) throw new Error(`Update check failed: HTTP ${res.status}`)
    const release = (await res.json()) as Release
    const version = (release.tag_name ?? '').replace(/^v/, '')
    const assets = release.assets ?? []
    const asset = assets.find((a) => a.name.endsWith(`${process.arch}.dmg`)) ?? assets.find((a) => a.name.endsWith('.dmg'))
    if (!version || !asset || !isNewer(version, app.getVersion())) {
      this.emit('update-not-available')
      return null
    }
    this.emit('update-available', { version })
    if (this.fetched === version && this.dmg) {
      this.emit('update-downloaded', { version })
      return null
    }
    void this.download(asset.browser_download_url, asset.size, version).catch((err: unknown) => this.emit('error', err))
    return null
  }

  private async download(url: string, size: number, version: string): Promise<void> {
    const res = await fetch(url, { headers: { 'user-agent': HEADERS['user-agent'] } })
    if (!res.ok || !res.body) throw new Error(`Update download failed: HTTP ${res.status}`)
    const total = Number(res.headers.get('content-length')) || size || 0
    const file = join(await mkdtemp(join(tmpdir(), 'dia-update-')), 'update.dmg')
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
    await pipeline(body, createWriteStream(file))
    this.dmg = file
    this.fetched = version
    this.emit('update-downloaded', { version })
  }

  quitAndInstall(): void {
    void this.install().catch((err: unknown) => this.emit('error', err))
  }

  private async install(): Promise<void> {
    if (!this.dmg) throw new Error('No downloaded update')
    const target = resolve(dirname(app.getPath('exe')), '..', '..') // …/Design Insaeit Agent.app
    if (!target.endsWith('.app')) throw new Error(`Cannot locate the app bundle: ${target}`)
    const mount = await mkdtemp(join(tmpdir(), 'dia-mount-'))
    await run('/usr/bin/hdiutil', ['attach', '-nobrowse', '-readonly', '-mountpoint', mount, this.dmg])
    try {
      const name = (await readdir(mount)).find((n) => n.endsWith('.app'))
      if (!name) throw new Error('Update image contains no app')
      const source = join(mount, name)
      const { stdout } = await run('/usr/bin/defaults', ['read', join(source, 'Contents', 'Info'), 'CFBundleIdentifier'])
      if (stdout.trim() !== BUNDLE_ID) throw new Error(`Update is not ${BUNDLE_ID}`)
      const staged = `${target}.update`
      const old = `${target}.old`
      await rm(staged, { recursive: true, force: true })
      await rm(old, { recursive: true, force: true })
      await run('/usr/bin/ditto', [source, staged])
      await run('/usr/bin/xattr', ['-dr', 'com.apple.quarantine', staged]).catch(() => {})
      await rename(target, old)
      try {
        await rename(staged, target)
      } catch (err) {
        await rename(old, target) // keep the running version in place
        throw err
      }
      await rm(old, { recursive: true, force: true }).catch(() => {})
    } finally {
      await run('/usr/bin/hdiutil', ['detach', mount, '-force']).catch(() => {})
    }
    app.relaunch()
    app.exit(0)
  }
}

export const autoUpdater = new ForkUpdater()
