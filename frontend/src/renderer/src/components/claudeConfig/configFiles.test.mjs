import { expect, test } from 'bun:test'
import {
  addHook, addRule, agentFileName, appendMemoryNote, contextBreakdown, formatInr, joinPath, listHooks,
  listRules, moveRule, parseAgent, parseSettings, removeHook, removeRule, serializeAgent,
  serializeSettings, setDefaultMode, settingsPath, validateRule,
} from './configFiles.ts'

test('parseSettings tolerates empty, rejects invalid and non-objects', () => {
  expect(parseSettings(null)).toEqual({ ok: true, value: {} })
  expect(parseSettings('  ')).toEqual({ ok: true, value: {} })
  expect(parseSettings('{oops').ok).toBe(false)
  expect(parseSettings('[1]').ok).toBe(false)
})

test('round trip keeps unknown keys regardless of formatting', () => {
  const src = '{"env":{"A":"1"},"model":"opus","permissions":{"allow":["Read"],"extra":{"x":1}}}'
  const parsed = parseSettings(src)
  if (!parsed.ok) throw new Error('parse')
  const next = addRule(parsed.value, 'deny', 'Bash(rm:*)')
  const again = parseSettings(serializeSettings(next))
  if (!again.ok) throw new Error('parse')
  expect(again.value.env).toEqual({ A: '1' })
  expect(again.value.model).toBe('opus')
  expect((again.value.permissions).extra).toEqual({ x: 1 })
  expect(listRules(again.value, 'allow')).toEqual(['Read'])
  expect(listRules(again.value, 'deny')).toEqual(['Bash(rm:*)'])
})

test('hooks: add merges into matching matcher group, remove prunes empties, others kept', () => {
  let s = { theme: 'x', hooks: { Stop: [{ hooks: [{ type: 'command', command: 'echo keep' }] }] } }
  s = addHook(s, { event: 'PreToolUse', matcher: 'Bash', command: 'a.sh', timeout: 5 })
  s = addHook(s, { event: 'PreToolUse', matcher: 'Bash', command: 'b.sh' })
  expect(s.hooks.PreToolUse).toHaveLength(1)
  expect(listHooks(s).map((h) => h.command)).toEqual(['echo keep', 'a.sh', 'b.sh'])
  const a = listHooks(s).find((h) => h.command === 'a.sh')
  s = removeHook(s, a)
  expect(listHooks(s).map((h) => h.command)).toEqual(['echo keep', 'b.sh'])
  const b = listHooks(s).find((h) => h.command === 'b.sh')
  s = removeHook(s, b)
  expect(s.hooks.PreToolUse).toBeUndefined()
  expect(s.theme).toBe('x')
  s = removeHook(s, listHooks(s)[0])
  expect(s.hooks).toBeUndefined()
})

test('hooks: preserves unknown group keys and does not mutate input', () => {
  const s = { hooks: { Stop: [{ matcher: '', custom: 1, hooks: [{ type: 'command', command: 'x' }, { type: 'command', command: 'y' }] }] } }
  const snap = JSON.stringify(s)
  const next = removeHook(s, { event: 'Stop', groupIndex: 0, hookIndex: 0 })
  expect(JSON.stringify(s)).toBe(snap)
  expect(next.hooks.Stop[0].custom).toBe(1)
})

test('permissions: dedupe, move, remove, default mode, validate', () => {
  let s = { permissions: { allow: ['Read'], additionalDirectories: ['/x'] } }
  s = addRule(s, 'allow', 'Read')
  expect(listRules(s, 'allow')).toEqual(['Read'])
  s = moveRule(s, 'allow', 'ask', 'Read')
  expect(listRules(s, 'allow')).toEqual([])
  expect(listRules(s, 'ask')).toEqual(['Read'])
  s = setDefaultMode(s, 'plan')
  expect(s.permissions.defaultMode).toBe('plan')
  s = setDefaultMode(s, 'default')
  expect(s.permissions.defaultMode).toBeUndefined()
  expect(s.permissions.additionalDirectories).toEqual(['/x'])
  s = removeRule(s, 'ask', 'Read')
  expect(listRules(s, 'ask')).toEqual([])
  expect(validateRule('Bash(npm run test:*)')).toBeNull()
  expect(validateRule('mcp__srv__tool')).toBeNull()
  expect(validateRule('bad rule')).not.toBeNull()
  expect(validateRule('')).not.toBeNull()
})

test('agents: parse and edit keep unknown frontmatter and body', () => {
  const src = '---\nname: reviewer\ndescription: "Reviews: code"\ncolor: blue\ntools: Read, Grep\n---\nYou review.\n\nBe terse.\n'
  const doc = parseAgent(src)
  expect(doc.name).toBe('reviewer')
  expect(doc.description).toBe('Reviews: code')
  expect(doc.tools).toBe('Read, Grep')
  const out = serializeAgent({ ...doc, model: 'sonnet', tools: '' }, src)
  expect(out).toContain('color: blue')
  expect(out).toContain('model: sonnet')
  expect(out).not.toContain('tools:')
  expect(out).toContain('description: "Reviews: code"')
  expect(out.endsWith('You review.\n\nBe terse.\n')).toBe(true)
  expect(parseAgent(out).model).toBe('sonnet')
})

test('agents: new file and file name slug', () => {
  const out = serializeAgent({ name: 'a', description: 'd', tools: '', model: '', body: 'hi\n' })
  expect(out).toBe('---\nname: a\ndescription: d\n---\nhi\n')
  expect(agentFileName(' My Agent! ')).toBe('my-agent.md')
  expect(agentFileName('!!!')).toBeNull()
})

test('paths and memory helpers', () => {
  expect(joinPath('/a/b/', '/.claude/', 'x.json')).toBe('/a/b/.claude/x.json')
  expect(settingsPath('local', '/cfg', '/p')).toBe('/p/.claude/settings.local.json')
  expect(settingsPath('project', '/cfg', null)).toBeNull()
  expect(appendMemoryNote('', '# use bun')).toBe('- use bun\n')
  expect(appendMemoryNote('# T\n\n', 'x')).toBe('# T\n- x\n')
})

test('context and cost helpers', () => {
  expect(contextBreakdown({ contextTokens: 50, contextWindowTokens: 200 }, 10)).toEqual({
    used: 50, window: 200, percent: 25, memoryTokens: 10, otherTokens: 40,
  })
  expect(contextBreakdown({}, 10).percent).toBeNull()
  expect(formatInr(1234.5)).toBe('₹1,234.50')
  expect(formatInr(null)).toBe('n/a')
})
