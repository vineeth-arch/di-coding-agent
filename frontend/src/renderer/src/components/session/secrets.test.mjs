import { expect, test } from 'bun:test'
import { findSecrets, hasSecret, removeSecrets } from './secrets'

// Built from pieces so secret scanners do not flag this file.
const body = 'Ab3' + 'dEf9GhJ2kLm5NpQ7rSt1UvW4xYz8AbC6dEf0'
const samples = {
  'API key': ['sk' + '-proj-' + body, 'sk' + '-ant-api03-' + body, 'sk' + '_live_' + body],
  'GitHub token': ['ghp' + '_' + body, 'gho' + '_' + body, 'github' + '_pat_' + body],
  'Slack token': ['xox' + 'b-12345678901-' + body],
  'AWS access key': ['AKIA' + 'IOSFODNN7QWERTY2', 'ASIA' + 'IOSFODNN7QWERTY2'],
  'Google key or token': ['AIza' + body, 'ya29' + '.' + body, '1//0' + body],
  'Private key': ['-----BEGIN ' + 'PRIVATE KEY-----\nMIIabc\n-----END ' + 'PRIVATE KEY-----', '-----BEGIN ' + 'OPENSSH PRIVATE KEY-----\nabc'],
  JWT: ['eyJ' + 'hbGciOiJIUzI1NiJ9.eyJ' + 'zdWIiOiIxMjM0NSJ9.' + body],
  'Bearer token': ['Bearer ' + body],
  Secret: ['password=' + body, 'CLIENT_SECRET: "' + body + '"', '{"api_key": "' + body + '"}', 'access_token=' + body],
}

test('each kind of secret is found, masked, and removable', () => {
  for (const [kind, values] of Object.entries(samples)) {
    for (const value of values) {
      const text = `please use ${value} now`
      const [found] = findSecrets(text)
      expect([value, found?.kind]).toEqual([value, kind])
      expect(found.masked).not.toContain(body.slice(4, 20))
      expect(removeSecrets(text)).not.toContain(body.slice(4, 20))
      expect(removeSecrets(text)).toStartWith('please use ')
    }
  }
})

test('look-alikes do not trigger', () => {
  const lookAlikes = [
    'commit 4cb91949bf1e2a7c0d9b8e6f5a4c3b2d1e0f9a8b',
    'id 550e8400-e29b-41d4-a716-446655440000',
    'sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08',
    'token: 550e8400-e29b-41d4-a716-446655440000',
    'secret=9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08',
    'data:image/png;base64,iVBORw0KGgo+AKIA' + 'IOSFODNN7QWERTY2/AIza' + body + '+ya29AAAA==',
    'the task-force-reservation-system-2024 and risk-assessment-for-the-year-2025',
    'sk-this-is-not-a-real-key-at-all',
    'password: string\nconst token = await getToken()\napiKey: process.env.OPENAI_API_KEY',
    'token: this.props.userToken2Value',
    'Bearer authentication is described in chapter 12',
    'ghp_ is the GitHub prefix, -----BEGIN CERTIFICATE-----',
    'see src/components/AKIAnavigation.tsx and eyJ.eyJ.x',
  ]
  for (const text of lookAlikes) expect([text, hasSecret(text)]).toEqual([text, false])
})

test('two keys are both removed and the text between stays', () => {
  const text = `a ${samples['GitHub token'][0]} b ${samples.JWT[0]} c`
  expect(findSecrets(text)).toHaveLength(2)
  expect(removeSecrets(text)).toBe('a  b  c')
})
