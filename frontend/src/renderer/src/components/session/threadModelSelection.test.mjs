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

import {
  cancelPendingPayload,
  canConfirmModelChange,
  modelChangeResult,
  preflightFromError,
  preflightState,
} from './threadModelSelection'

const okPre = { ok: true, reachable: true }
const confirmBase = { changed: true, preflight: okPre, checking: false, inFlight: false, selectionReady: true }

test('modelChangeResult derives applied, queued and error', () => {
  const prev = { model: 'sonnet', agent: 'claude' }
  expect(modelChangeResult({ id: 's', model: 'opus' }, null, prev)).toEqual({ kind: 'applied', model: 'opus' })
  expect(
    modelChangeResult({ id: 's', next_model: { agent: 'claude', model: 'opus' } }, null, prev),
  ).toEqual({ kind: 'queued', model: 'opus', previousModel: 'sonnet' })
  expect(modelChangeResult(undefined, new Error('boom'), prev)).toEqual({ kind: 'error', message: 'boom' })
})

test('canConfirmModelChange rules', () => {
  expect(canConfirmModelChange(confirmBase)).toBe(true)
  expect(canConfirmModelChange({ ...confirmBase, preflight: { ok: false, reachable: true } })).toBe(false)
  expect(canConfirmModelChange({ ...confirmBase, preflight: undefined })).toBe(false)
  expect(canConfirmModelChange({ ...confirmBase, changed: false })).toBe(false)
  expect(canConfirmModelChange({ ...confirmBase, inFlight: true })).toBe(false)
  expect(canConfirmModelChange({ ...confirmBase, checking: true })).toBe(false)
})

test('preflightState maps checking, ready and blocked', () => {
  expect(preflightState(true, okPre)).toBe('checking')
  expect(preflightState(false, okPre)).toBe('ready')
  expect(preflightState(false, { ok: false, reachable: false })).toBe('blocked')
  expect(preflightState(false, undefined)).toBe('idle')
})

test('cancelPendingPayload equals the current selection', () => {
  const session = { id: 's', runtime_ref: { agent: 'codex' }, model: 'gpt-6', model_provider: 'openai', reasoning_effort: 'high', next_model: { agent: 'claude', model: 'opus' } }
  expect(cancelPendingPayload(session)).toEqual({ agent: 'codex', model: 'gpt-6', model_provider: 'openai', reasoning_effort: 'high' })
})

test('preflight 404 is treated as ok', () => {
  expect(preflightFromError(404)).toEqual({ ok: true, reachable: true })
  expect(preflightFromError(500)).toBeNull()
})
