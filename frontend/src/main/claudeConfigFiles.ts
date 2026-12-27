import { ipcMain } from 'electron'
import { existsSync } from 'node:fs'
import { mkdir, readFile, readdir, realpath, rename, rm, writeFile } from 'node:fs/promises'
import { homedir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { CLAUDE_CONFIG_FILES_CHANNEL, isClaudeConfigPath } from '@shared/claudeConfigFiles'
import type { createConnectionSession } from '@main/connectionSession'

// The app runs Claude with CLAUDE_CONFIG_DIR=<jaz root>/acp/claude (Jaz
// profile); fall back to the stock ~/.claude used by terminal Claude Code.
export function claudeConfigDir(env = process.env): string {
  if (env['CLAUDE_CONFIG_DIR']?.trim()) return resolve(env['CLAUDE_CONFIG_DIR'].trim())
  const jaz = join(env['DICODING_HOME']?.trim() || join(homedir(), '.dicoding'), 'acp', 'claude')
  return existsSync(jaz) ? jaz : join(homedir(), '.claude')
}

// Resolve symlinks on the deepest existing ancestor so a link inside .claude/
// can't point the write somewhere else.
async function checked(path: string): Promise<string> {
  if (typeof path !== 'string' || !path.startsWith('/')) throw new Error('absolute path required')
  let probe = resolve(path)
  const rest: string[] = []
  while (!existsSync(probe) && probe !== '/') {
    rest.unshift(probe.slice(dirname(probe).length + 1))
    probe = dirname(probe)
  }
  const real = join(await realpath(probe), ...rest)
  if (!isClaudeConfigPath(real, await realpath(claudeConfigDir()).catch(() => claudeConfigDir()))) {
    throw new Error('not a Claude config path')
  }
  return real
}

export function installClaudeConfigFiles(connection: Pick<ReturnType<typeof createConnectionSession>, 'authorize'>): void {
  ipcMain.handle(CLAUDE_CONFIG_FILES_CHANNEL, async (event, action: string, path?: string, content?: string) => {
    connection.authorize(event)
    switch (action) {
      case 'configDir':
        return claudeConfigDir()
      case 'readText': {
        const file = await checked(path ?? '')
        return readFile(file, 'utf8').catch((err: NodeJS.ErrnoException) => {
          if (err.code === 'ENOENT') return null
          throw err
        })
      }
      case 'writeText': {
        const file = await checked(path ?? '')
        if (typeof content !== 'string' || !/\.(json|md)$/.test(file)) throw new Error('only .json and .md files')
        await mkdir(dirname(file), { recursive: true })
        // Temp file + rename so a crash never leaves a truncated settings file.
        const temp = `${file}.${process.pid}.${Date.now()}.tmp`
        await writeFile(temp, content, 'utf8')
        await rename(temp, file).catch(async (err) => {
          await rm(temp, { force: true })
          throw err
        })
        return
      }
      case 'listDir': {
        const dir = await checked(path ?? '')
        return readdir(dir).catch((err: NodeJS.ErrnoException) => {
          if (err.code === 'ENOENT') return []
          throw err
        })
      }
      case 'removeFile': {
        const file = await checked(path ?? '')
        if (!/\.(json|md)$/.test(file)) throw new Error('only .json and .md files')
        await rm(file, { force: true })
        return
      }
      default:
        throw new Error(`unknown action ${action}`)
    }
  })
}
