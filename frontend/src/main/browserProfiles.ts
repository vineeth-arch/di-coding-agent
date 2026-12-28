import { createHash } from 'node:crypto'
import { access, readFile } from 'node:fs/promises'
import { homedir } from 'node:os'
import { basename, join, resolve, sep } from 'node:path'
import type { BrowserProfile } from '@shared/browserProfile'

export type LocalBrowserProfile = Omit<BrowserProfile, 'cookies' | 'passwords'> & {
  database?: string
  passwordDatabases: string[]
  family: 'chromium' | 'firefox'
  keychainService?: string
}

export async function discoverBrowserProfiles(
  home = homedir(),
  platform = process.platform,
  appData = process.env.APPDATA,
): Promise<LocalBrowserProfile[]> {
  const profiles: LocalBrowserProfile[] = []
  const permissionDenied: string[] = []
  if (platform === 'darwin') {
    for (const [browser, directory, keychainService] of [
      ['Chrome', 'Google/Chrome', 'Chrome Safe Storage'],
      ['Edge', 'Microsoft Edge', 'Microsoft Edge Safe Storage'],
      ['Arc', 'Arc/User Data', 'Arc Safe Storage'],
      ['Ardia', 'com.ardia.browser/Chromium', 'Ardia Safe Storage'],
    ]) {
      const root = join(home, 'Library/Application Support', directory)
      let state: string | undefined
      try {
        state = await optionalText(join(root, 'Local State'))
      } catch (error) {
        if (isPermissionError(error)) {
          permissionDenied.push(browser)
          continue
        }
        throw error
      }
      if (!state) {
        continue
      }
      let info: Record<string, { name?: unknown }>
      try {
        info = JSON.parse(state).profile?.info_cache ?? {}
      } catch {
        throw new Error(`${browser} profile details could not be read. Close the browser and try again.`)
      }
      for (const [folder, metadata] of Object.entries(info)) {
        if (basename(folder) !== folder || folder === '.' || folder === '..') {
          continue
        }
        const directory = join(root, folder)
        try {
          const databases = await Promise.all(['Network/Cookies', 'Cookies', 'Login Data', 'Login Data For Account'].map(async (name) => {
            const file = join(directory, name)
            return await exists(file) ? file : undefined
          }))
          const database = databases[0] ?? databases[1]
          const passwordDatabases = databases.slice(2).filter((file): file is string => Boolean(file))
          if (database || passwordDatabases.length) {
            profiles.push({
              id: profileID(directory), browser,
              name: typeof metadata?.name === 'string' ? metadata.name : folder,
              database, passwordDatabases, family: 'chromium', keychainService,
            })
          }
        } catch (error) {
          if (isPermissionError(error)) {
            permissionDenied.push(browser)
            break
          }
          throw error
        }
      }
    }
  }
  const firefoxRoots = platform === 'darwin'
    ? [join(home, 'Library/Application Support/Firefox')]
    : platform === 'win32'
      ? [join(appData || join(home, 'AppData/Roaming'), 'Mozilla/Firefox')]
      : [join(home, '.mozilla/firefox'), join(home, 'snap/firefox/common/.mozilla/firefox'), join(home, '.var/app/org.mozilla.firefox/.mozilla/firefox')]
  for (const root of firefoxRoots) {
    let ini: string | undefined
    try {
      ini = await optionalText(join(root, 'profiles.ini'))
    } catch (error) {
      if (isPermissionError(error)) {
        permissionDenied.push('Firefox')
        continue
      }
      throw error
    }
    if (!ini) {
      continue
    }
    for (const section of ini.split(/^\[/m).slice(1)) {
      if (!/^Profile\d+\]/.test(section)) {
        continue
      }
      const fields = new Map(section.split(/\r?\n/).slice(1).flatMap((line) => {
        const split = line.indexOf('=')
        return split < 0 ? [] : [[line.slice(0, split).trim(), line.slice(split + 1).trim()] as const]
      }))
      const folder = fields.get('Path')
      if (!folder) {
        continue
      }
      const directory = fields.get('IsRelative') === '0' ? resolve(folder) : resolve(root, folder.split('/').join(sep))
      const database = join(directory, 'cookies.sqlite')
      try {
        if (await exists(database)) {
          profiles.push({ id: profileID(database), browser: 'Firefox', name: fields.get('Name') || basename(directory), database, passwordDatabases: [], family: 'firefox' })
        }
      } catch (error) {
        if (isPermissionError(error)) {
          permissionDenied.push('Firefox')
          break
        }
        throw error
      }
    }
  }
  if (profiles.length === 0 && permissionDenied.length > 0) {
    const browsers = [...new Set(permissionDenied)].join(', ')
    const hint = platform === 'darwin'
      ? ' Grant access in System Settings → Privacy & Security → Full Disk Access (or App Data), then try again.'
      : ''
    throw new Error(`Cannot read ${browsers} profile data (permission denied).${hint}`)
  }
  return [...new Map(profiles.map((profile) => [profile.id, profile])).values()]
}

function isPermissionError(error: unknown): boolean {
  const cause = (error as { cause?: NodeJS.ErrnoException } | undefined)?.cause
  const code = cause?.code ?? (error as NodeJS.ErrnoException | undefined)?.code
  return code === 'EPERM' || code === 'EACCES'
}

function profileID(database: string): string {
  return createHash('sha256').update(database).digest('hex').slice(0, 24)
}

async function optionalText(file: string): Promise<string | undefined> {
  try {
    return await readFile(file, 'utf8')
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
      return undefined
    }
    throw new Error('Browser profiles could not be read. Check that Design Insaeit Agent has access to your browser data.', { cause: error })
  }
}

async function exists(file: string): Promise<boolean> {
  try {
    await access(file)
    return true
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
      return false
    }
    throw new Error('Browser profiles could not be read. Check that Design Insaeit Agent has access to your browser data.', { cause: error })
  }
}
