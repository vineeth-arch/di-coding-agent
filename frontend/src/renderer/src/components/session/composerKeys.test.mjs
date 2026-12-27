import { expect, test } from 'bun:test'
import {
  bashRequestPrompt, escapeAction, getVerboseTranscript, isShiftTab, isVerboseToggle, nextMode, parsePrefix, toggleVerboseTranscript,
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
