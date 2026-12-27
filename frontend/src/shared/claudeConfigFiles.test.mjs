import { expect, test } from 'bun:test'
import { isClaudeConfigPath } from './claudeConfigFiles'

const dir = '/Users/u/.dicoding/acp/claude'
test('allows the config dir tree, .claude dirs and memory files', () => {
  expect(isClaudeConfigPath(dir + '/settings.json', dir)).toBe(true)
  expect(isClaudeConfigPath(dir + '/agents/reviewer.md', dir)).toBe(true)
  expect(isClaudeConfigPath('/repo/.claude/settings.local.json', '/x')).toBe(true)
  expect(isClaudeConfigPath('/repo/.claude', '/x')).toBe(true)
  expect(isClaudeConfigPath('/repo/CLAUDE.md', '/x')).toBe(true)
})
test('rejects everything else', () => {
  expect(isClaudeConfigPath('/Users/u/.ssh/id_rsa', dir)).toBe(false)
  expect(isClaudeConfigPath('/repo/.claude/../.env', '/x')).toBe(false)
  expect(isClaudeConfigPath('relative/CLAUDE.md', '/x')).toBe(false)
  expect(isClaudeConfigPath(dir + '-evil/settings.json', dir)).toBe(false)
  expect(isClaudeConfigPath('/repo/src/app.ts', '/x')).toBe(false)
})
