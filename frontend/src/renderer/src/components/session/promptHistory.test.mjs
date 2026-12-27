import { expect, test } from 'bun:test'
import { historyPrompts, historyStep } from './promptHistory'

const key = 'ghp' + '_' + 'Ab3dEf9GhJ2kLm5NpQ7rSt1UvW4xYz8'
const prompts = historyPrompts([
  { text: 'first' },
  { text: 'second\nline two' },
  { text: 'second\nline two' },
  { text: 'token ' + key },
  { text: '  ' },
  { text: 'third' },
])

// A tiny box: applies each step the way the composer does.
function box() {
  const state = { text: '', caret: 0, at: null, singleLine: true }
  state.press = (name) => {
    const step = historyStep({ ...state, key: name, prompts })
    if (!step) return false
    state.at = step.at
    state.text = step.at?.text ?? ''
    state.caret = state.text.length
    state.singleLine = !state.text.includes('\n')
    return true
  }
  return state
}

test('history skips keys, blanks and repeats', () => {
  expect(prompts).toEqual(['first', 'second\nline two', 'third'])
})

test('Up walks back through prompts and Down returns to the empty box', () => {
  const composer = box()
  expect(composer.press('ArrowDown')).toBe(false)
  composer.press('ArrowUp')
  expect(composer.text).toBe('third')
  composer.press('ArrowUp')
  expect(composer.text).toBe('second\nline two')
  composer.press('ArrowDown')
  expect(composer.text).toBe('third')
  composer.press('ArrowDown')
  expect(composer.text).toBe('')
})

test('Up moves the caret inside multi-line text until it reaches the start', () => {
  const composer = box()
  composer.press('ArrowUp')
  composer.press('ArrowUp')
  expect(composer.press('ArrowUp')).toBe(false)
  composer.caret = 3
  expect(composer.press('ArrowUp')).toBe(false)
  expect(composer.press('ArrowDown')).toBe(false)
  composer.caret = 0
  expect(composer.press('ArrowUp')).toBe(true)
  expect(composer.text).toBe('first')
  expect(composer.press('ArrowUp')).toBe(false)
})

test('an edited or typed draft is left alone and history is unchanged', () => {
  const composer = box()
  composer.press('ArrowUp')
  composer.text = 'third, but edited'
  composer.caret = composer.text.length
  expect(composer.press('ArrowUp')).toBe(false)
  composer.caret = 0
  expect(composer.press('ArrowUp')).toBe(false)
  composer.text = ''
  composer.press('ArrowUp')
  expect(composer.text).toBe('third')
})
