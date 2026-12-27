import { homedir } from 'node:os'
import { join } from 'node:path'

export const dataRoot = (): string => process.env['DICODING_HOME']?.trim() || join(homedir(), '.dicoding')
