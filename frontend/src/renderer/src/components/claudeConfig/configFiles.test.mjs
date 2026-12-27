import { expect, test } from 'bun:test'
import {
  addHook, addRule, agentFileName, agentSlug, createAgent, decodeScalar, encodeScalar, memoryConflict, appendMemoryNote, contextBreakdown, formatInr, joinPath, listHooks,
  listRules, moveRule, parseAgent, parseSettings, removeHook, removeRule, serializeAgent,
  serializeSettings, setDefaultMode, settingsPath, validateRule,
} from './configFiles.ts'
import { createRequestGuard, createSerialQueue } from './concurrency.ts'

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
  const next = removeHook(s, listHooks(s)[0])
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

const FM = (lines, body = 'Body\n') => `---\n${lines.join('\n')}\n---\n${body}`

test('agents: tools as a YAML list or block scalar is locked and survives any save', () => {
  const src = FM(['name: a', 'description: >', '  long text', '  more', 'tools:', '  - Read', '  - Grep', 'model: opus'])
  const doc = parseAgent(src)
  expect(doc.locked).toEqual(['description', 'tools'])
  const out = serializeAgent({ ...doc, tools: '', description: '', model: 'sonnet' }, src)
  expect(out).toContain('tools:\n  - Read\n  - Grep')
  expect(out).toContain('description: >\n  long text\n  more')
  expect(out).toContain('model: sonnet')
  expect(parseAgent(FM(['name: a', 'tools: [Read, Grep]'])).locked).toEqual(['tools'])
})

test('agents: untouched keys keep their exact original lines', () => {
  const src = FM(['name:   spaced', "description: 'it''s #1'", 'tools: Read   # trailing', 'color: blue'])
  const doc = parseAgent(src)
  expect(doc.description).toBe("it's #1")
  expect(doc.tools).toBe('Read')
  expect(serializeAgent(doc, src)).toBe(src)
  expect(serializeAgent({ ...doc, model: 'x' }, src)).toContain("description: 'it''s #1'")
})

test('agents: CRLF files and empty frontmatter are handled', () => {
  const src = '---\r\nname: a\r\ndescription: d\r\n---\r\nhi\r\n'
  expect(serializeAgent(parseAgent(src), src)).toBe(src)
  expect(parseAgent('---\n---\nbody').body).toBe('body')
})

test('agents: escape decoding', () => {
  expect(decodeScalar('"a\\\\b\\"c\\"\\n\\t\\u00e9"')).toBe('a\\b"c"\n\t\u00e9')
  expect(decodeScalar("'it''s'")).toBe("it's")
})

test('agents: encode quotes indicators, reserved words and numbers', () => {
  for (const v of ['[x]', '{a}', '*a', '&a', '!t', '%p', '@u', '`c', '|b', '>f', '-x', '?q', ':c', '#h', ',c', "'s", 'true', 'No', 'null', '~', '12', '1.5e3', '0x1F', '']) {
    expect(encodeScalar(v)).toBe(JSON.stringify(v))
    expect(decodeScalar(encodeScalar(v))).toBe(v)
  }
  expect(encodeScalar('Read, Grep')).toBe('Read, Grep')
})

test('agents: parse(serialize(x)) == x for tricky strings, and saving again does not grow', () => {
  const alphabet = ['a', 'Z', ' ', '\\', '"', "'", ':', '#', '\n', '\t', '-', '[', '{', '!', '&', '*', '\u00e9', '\u2028', '\u0001', '0', '.']
  let seed = 7
  const rnd = () => ((seed = (seed * 1103515245 + 12345) & 0x7fffffff) / 0x7fffffff)
  const samples = ['\\n', 'a\\', '\\"', 'x: y', "it's \"q\"", ' lead', 'trail ', 'a #b']
  for (let i = 0; i < 400; i++) {
    let v = ''
    for (let n = Math.floor(rnd() * 12); n > 0; n--) v += alphabet[Math.floor(rnd() * alphabet.length)]
    samples.push(v)
  }
  for (const v of samples) {
    const out = serializeAgent({ name: 'a', description: v, tools: v, model: v, body: 'b\n' })
    const back = parseAgent(out)
    expect(back.description).toBe(v)
    expect(back.tools).toBe(v)
    expect(serializeAgent(back, out)).toBe(out)
  }
})

test('agents: createAgent refuses an existing slug, writes the slug as name', async () => {
  const files = new Map([['/d/reviewer.md', 'old']])
  const bridge = { readText: async (p) => files.get(p) ?? null, writeText: async (p, c) => void files.set(p, c) }
  const dup = await createAgent(bridge, '/d', { name: 'Reviewer', description: 'x', tools: '', model: '', body: '' })
  expect(dup.error).toContain('already exists')
  expect(files.get('/d/reviewer.md')).toBe('old')
  const ok = await createAgent(bridge, '/d', { name: 'My Agent!', description: 'x', tools: '', model: '', body: 'p\n' })
  expect(ok.file).toBe('my-agent.md')
  expect(parseAgent(files.get('/d/my-agent.md')).name).toBe('my-agent')
  expect(agentSlug('A  B')).toBe('a-b')
})

test('hooks/rules: stale target is refused, not mutated', () => {
  const s = { hooks: { Stop: [{ hooks: [{ type: 'command', command: 'x' }] }] }, permissions: { allow: ['Read'] } }
  const h = listHooks(s)[0]
  expect(() => removeHook(s, { ...h, command: 'other' })).toThrow('changed')
  expect(() => removeHook(s, { ...h, hookIndex: 3 })).toThrow('changed')
  expect(() => removeHook(s, { ...h, matcher: 'Bash' })).toThrow('changed')
  expect(() => moveRule(s, 'allow', 'deny', 'Write')).toThrow('changed')
  expect(() => removeRule(s, 'allow', 'Write')).toThrow('changed')
})

test('hooks/rules: malformed shapes error instead of being replaced', () => {
  expect(() => addHook({ hooks: [] }, { event: 'Stop', command: 'x' })).toThrow('not an object')
  expect(() => addHook({ hooks: { Stop: {} } }, { event: 'Stop', command: 'x' })).toThrow('not a list')
  expect(() => addHook({ hooks: { Stop: [{ hooks: 'x' }] } }, { event: 'Stop', command: 'x' })).toThrow('not a list')
  expect(() => addRule({ permissions: 'x' }, 'allow', 'Read')).toThrow('not an object')
  expect(() => addRule({ permissions: { allow: 'Read' } }, 'allow', 'Write')).toThrow('not a list')
  expect(() => setDefaultMode({ permissions: [] }, 'plan')).toThrow('not an object')
})

test('serial queue runs jobs in order even after a failure', async () => {
  const q = createSerialQueue()
  const log = []
  const a = q.run(async () => { await new Promise((r) => setTimeout(r, 20)); log.push('a') })
  const b = q.run(async () => { log.push('b'); throw new Error('x') })
  const c = q.run(async () => { log.push('c') })
  await a
  await expect(b).rejects.toThrow('x')
  await c
  expect(log).toEqual(['a', 'b', 'c'])
})

test('request guard only accepts the latest id', () => {
  const g = createRequestGuard()
  const first = g.next()
  const second = g.next()
  expect(g.isCurrent(first)).toBe(false)
  expect(g.isCurrent(second)).toBe(true)
})

test('memoryConflict detects disk drift, treating missing as empty', () => {
  expect(memoryConflict('a', 'a')).toBe(false)
  expect(memoryConflict('', null)).toBe(false)
  expect(memoryConflict('a', 'b')).toBe(true)
  expect(memoryConflict('a', null)).toBe(true)
})

test('formatInr guards non-finite and handles sign', () => {
  expect(formatInr(NaN)).toBe('n/a')
  expect(formatInr(Infinity)).toBe('n/a')
  expect(formatInr(-5)).toBe('-₹5.00')
  expect(formatInr(0)).toBe('₹0.00')
  expect(formatInr(0.001)).toBe('<₹0.01')
  expect(formatInr(-0.001)).toBe('-<₹0.01')
})
