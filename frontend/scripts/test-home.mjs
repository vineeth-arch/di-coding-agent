// Tests must never read or write the installed app's data in ~/.dicoding.
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import process from 'node:process'

process.env.DICODING_HOME = join(tmpdir(), 'dicoding-test-home')
