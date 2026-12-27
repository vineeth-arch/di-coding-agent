import { expect, test } from 'bun:test'
import { mkdtemp, readdir, readFile, rm, stat } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { appendLog, redact } from './logFile'

test('redact masks keys, tokens and URL credentials', () => {
  const secret = 'S3cretValue0123456789'
  for (const line of [
    `client: http://127.0.0.1:1/?key=${secret}`,
    `msg="login" api_key="${secret}" token=${secret}&x=1`,
    `{"access_token":"${secret}","api_key": "${secret}"}`,
    `Authorization: Bearer ${secret}`,
    `provider sk-proj-${secret} rejected`,
    `push with ghp_${secret} and github_pat_${secret}`,
    `clone https://me:${secret}@example.com/repo.git`,
    `clone https://${secret}@example.com/repo.git`,
  ]) {
    expect(redact(line)).not.toContain(secret)
  }
  expect(redact('listening on http://127.0.0.1:5399/health task-runner ready')).toBe(
    'listening on http://127.0.0.1:5399/health task-runner ready',
  )
})

test('appendLog redacts and rotates into at most five files', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dia-log-'))
  const file = join(dir, 'logs', 'backend.log')
  try {
    for (let i = 0; i < 40; i++) appendLog(file, `${i} token=abcdef ${'x'.repeat(40)}\n`, 100)
    expect((await readdir(join(dir, 'logs'))).sort()).toEqual([
      'backend.log', 'backend.log.1', 'backend.log.2', 'backend.log.3', 'backend.log.4',
    ])
    const newest = await readFile(file, 'utf8')
    expect(newest).toStartWith('39 ')
    expect(newest).not.toContain('abcdef')
    expect((await stat(file)).size).toBeLessThanOrEqual(100)
  } finally {
    await rm(dir, { recursive: true, force: true })
  }
})
