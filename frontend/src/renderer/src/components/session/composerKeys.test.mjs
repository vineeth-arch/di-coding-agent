import { expect, test } from 'bun:test'
import {
  appendNote, bashRequestPrompt, configPanelCommand, escArmedAt, escapeAction, rewritesFiles, getVerboseTranscript, isShiftTab, isVerboseToggle, nextMode, parsePrefix, toggleVerboseTranscript,
} from './composerKeys'

const all = ['default', 'acceptEdits', 'plan', 'bypassPermissions']

test('Shift+Tab cycles default, acceptEdits, plan, back, skipping bypass when not offered', () => {
  const offered = ['default', 'acceptEdits', 'plan']
  expect(nextMode('default', offered)).toBe('acceptEdits')
  expect(nextMode('acceptEdits', offered)).toBe('plan')
  expect(nextMode('plan', offered)).toBe('default')
})

test('bypassPermissions joins the cycle only when offered', () => {
  expect(nextMode('plan', all)).toBe('bypassPermissions')
  expect(nextMode('bypassPermissions', all)).toBe('default')
})

test('unknown current mode starts the cycle; a single mode has no next', () => {
  expect(nextMode('weird', all)).toBe('default')
  expect(nextMode('default', ['default'])).toBeUndefined()
})

test('Esc cancels while a turn runs, even on an empty composer', () => {
  expect(escapeAction({ streaming: true, empty: true, lastEscAt: 100, now: 200 })).toBe('cancel')
})

test('first Esc arms, second within 600ms rewinds, a late second re-arms', () => {
  expect(escapeAction({ streaming: false, empty: true, lastEscAt: null, now: 1000 })).toBe('arm')
  expect(escapeAction({ streaming: false, empty: true, lastEscAt: 1000, now: 1600 })).toBe('rewind')
  expect(escapeAction({ streaming: false, empty: true, lastEscAt: 1000, now: 1601 })).toBe('arm')
})

test('Esc on a non-empty idle composer does nothing', () => {
  expect(escapeAction({ streaming: false, empty: false, lastEscAt: 1000, now: 1100 })).toBe('none')
})

test('! prefix parses a bash command and the prompt wraps it', () => {
  expect(parsePrefix('!ls -la')).toEqual({ kind: 'bash', command: 'ls -la' })
  expect(parsePrefix('!')).toBeNull()
  expect(bashRequestPrompt('ls')).toContain('```bash\nls\n```')
})

test('# prefix parses a single-line note but not headings or later lines', () => {
  expect(parsePrefix('#use pnpm')).toEqual({ kind: 'note', note: 'use pnpm' })
  expect(parsePrefix('## Heading')).toBeNull()
  expect(parsePrefix('#a\nmore')).toBeNull()
  expect(parsePrefix('hello !x')).toBeNull()
})

test('key predicates match only the exact chords', () => {
  expect(isShiftTab({ key: 'Tab', shiftKey: true })).toBe(true)
  expect(isShiftTab({ key: 'Tab' })).toBe(false)
  expect(isShiftTab({ key: 'Tab', shiftKey: true, ctrlKey: true })).toBe(false)
  expect(isVerboseToggle({ key: 'o', ctrlKey: true })).toBe(true)
  expect(isVerboseToggle({ key: 'o', metaKey: true })).toBe(false)
  expect(isVerboseToggle({ key: 'o' })).toBe(false)
})

test('Ctrl+O toggle flips verboseTranscript', () => {
  expect(getVerboseTranscript()).toBe(false)
  expect(toggleVerboseTranscript()).toBe(true)
  expect(toggleVerboseTranscript()).toBe(false)
})

test('# is not a note for headings, issue numbers or ##', () => {
  expect(parsePrefix('# Title')).toBeNull()
  expect(parsePrefix('#42 fix')).toBeNull()
  expect(parsePrefix('##')).toBeNull()
  expect(parsePrefix('#')).toBeNull()
})

test('! ignores !=, !!, "! x" and multi-line text', () => {
  expect(parsePrefix('!= x')).toBeNull()
  expect(parsePrefix('!!')).toBeNull()
  expect(parsePrefix('! ls')).toBeNull()
  expect(parsePrefix('!ls\nmore')).toBeNull()
})

test('bash fence outgrows the longest backtick run in the command', () => {
  expect(bashRequestPrompt('echo ````x````')).toContain('`````bash\necho ````x````\n`````')
  expect(bashRequestPrompt('ls')).toContain('```bash\nls\n```')
})

test('Esc repeat is ignored and a cancel never arms the double-Esc', () => {
  expect(escapeAction({ streaming: false, empty: true, lastEscAt: 1000, now: 1100, repeat: true })).toBe('none')
  expect(escapeAction({ streaming: true, empty: true, lastEscAt: null, now: 1, repeat: true })).toBe('none')
  expect(escArmedAt('cancel', 5)).toBeNull()
  expect(escArmedAt('arm', 5)).toBe(5)
  expect(escArmedAt('rewind', 5)).toBeNull()
})

test('IME composition suppresses Shift+Tab and Ctrl+O', () => {
  expect(isShiftTab({ key: 'Tab', shiftKey: true, isComposing: true })).toBe(false)
  expect(isVerboseToggle({ key: 'o', ctrlKey: true, isComposing: true })).toBe(false)
})

const res = (status, body = '') => ({ ok: status >= 200 && status < 300, status, text: async () => body })

test('appendNote starts a new file on 404 and appends otherwise', async () => {
  const writes = []
  await appendNote(async () => res(404), async (b) => writes.push(b), 'a')
  await appendNote(async () => res(200, 'x'), async (b) => writes.push(b), 'b')
  expect(writes).toEqual(['- a\n', 'x\n- b\n'])
})

test('appendNote never writes after a non-404 failed read', async () => {
  for (const status of [401, 403, 500]) {
    const writes = []
    await expect(appendNote(async () => res(status), async (b) => writes.push(b), 'n')).rejects.toThrow()
    expect(writes).toEqual([])
  }
})

test('code rewinds need confirmation, conversation-only does not', () => {
  expect(rewritesFiles('code')).toBe(true)
  expect(rewritesFiles('both')).toBe(true)
  expect(rewritesFiles('conversation')).toBe(false)
})

test('configPanelCommand matches only a lone config slash command', () => {
  for (const name of ['hooks', 'permissions', 'agents', 'memory', 'context', 'cost', 'mcp']) {
    expect(configPanelCommand(`/${name}`)).toBe(name)
    expect(configPanelCommand(`  /${name}  `)).toBe(name)
  }
  for (const text of ['/hooks add', '/compact', '/Hooks', 'hooks', '/hooks\nmore', '//hooks', '']) {
    expect(configPanelCommand(text)).toBeNull()
  }
})
