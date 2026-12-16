import { join, resolve } from 'node:path'
import { LOCAL_BACKEND_URL } from '@shared/localBackend'

function defaultAddrArg(): string[] {
  const host = new URL(LOCAL_BACKEND_URL).host
  return ['--addr', host]
}

export function localBackendCommand(packaged: boolean, args: string[] = []) {
  const fullArgs = args.includes('--addr') ? args : [...defaultAddrArg(), ...args]
  if (packaged) {
    const name = process.platform === 'win32' ? 'jaz.exe' : 'jaz'
    return { command: join(process.resourcesPath, 'bin', name), args: fullArgs }
  }
  return { command: 'go', args: ['run', './cmd/jaz', ...fullArgs], cwd: resolve(__dirname, '../../../backend') }
}
