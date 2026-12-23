import { expect, test } from 'bun:test'
import {
  normalizeModelProvider,
  pendingThreadModelApplied,
  threadModelSelectionChanged,
} from './threadModelSelection'

test('normalizeModelProvider strips agent-own-name providers case-insensitively', () => {
  expect(normalizeModelProvider('claude', 'claude')).toBe('')
  expect(normalizeModelProvider('claude', 'Claude')).toBe('')
  expect(normalizeModelProvider('codex', 'openai')).toBe('openai')
  expect(normalizeModelProvider('codex', undefined)).toBe('')
})

test('threadModelSelectionChanged treats claude stored provider as unchanged', () => {
  expect(
    threadModelSelectionChanged(
      { agent: 'claude', model_provider: 'claude', model: 'opus[1m]', reasoning_effort: 'medium' },
      { agent: 'claude', provider: '', model: 'opus[1m]', effort: 'medium' },
    ),
  ).toBe(false)

  expect(
    threadModelSelectionChanged(
      { agent: 'claude', model_provider: 'claude', model: 'sonnet', reasoning_effort: 'high' },
      { agent: 'claude', provider: '', model: 'opus[1m]', effort: 'medium' },
    ),
  ).toBe(true)

  expect(
    threadModelSelectionChanged(
      { agent: 'codex', model_provider: 'openai', model: 'gpt-6-astra', reasoning_effort: 'high' },
      { agent: 'claude', provider: '', model: 'opus[1m]', effort: 'medium' },
    ),
  ).toBe(true)
})

test('pendingThreadModelApplied tracks agent, provider, model, and effort', () => {
  const saved = {
    id: 's1',
    next_model: { agent: 'claude', model_provider: 'claude', model: 'opus[1m]', reasoning_effort: 'medium' },
  }
  expect(
    pendingThreadModelApplied(saved, {
      id: 's1',
      runtime_ref: { agent: 'claude' },
      model_provider: 'claude',
      model: 'opus[1m]',
      reasoning_effort: 'high',
    }),
  ).toBe(false)

  expect(
    pendingThreadModelApplied(saved, {
      id: 's1',
      runtime_ref: { agent: 'claude' },
      model_provider: 'claude',
      model: 'opus[1m]',
      reasoning_effort: 'medium',
    }),
  ).toBe(true)
})
