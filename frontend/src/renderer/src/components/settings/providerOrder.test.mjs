import { expect, test } from 'bun:test'
import { movedOrder, orderedProviders, routingModes } from './providerOrder'

const providers = [{ id: 'claude' }, { id: 'codex' }, { id: 'openrouter' }, { id: 'ollama' }]
const ids = (list) => list.map((p) => p.id)

test('providers are listed in the order automatic switching tries them, unlisted ones last', () => {
  expect(ids(orderedProviders(providers, ['codex', 'claude', 'grok', 'ollama']))).toEqual(['codex', 'claude', 'ollama', 'openrouter'])
})

test('moving a provider swaps it with its visible neighbour and keeps ids that are not on screen', () => {
  const order = ['codex', 'claude', 'grok', 'ollama']
  expect(movedOrder(providers, order, 'ollama', -1)).toEqual(['codex', 'ollama', 'grok', 'claude', 'openrouter'])
  expect(movedOrder(providers, order, 'ollama', 1)).toEqual(['codex', 'claude', 'grok', 'openrouter', 'ollama'])
  expect(movedOrder(providers, order, 'codex', -1)).toBeNull()
})

test('the routing list offers only modes that behave differently, and always the saved one', () => {
  const offered = (mode, advanced) => routingModes(mode, advanced).map((m) => m.id)
  expect(offered('auto_safe_fallback', false)).toEqual(['manual', 'suggest_fallback', 'auto_safe_fallback', 'highest_quota', 'local_only'])
  expect(offered('auto_safe_fallback', true)).toContain('task_based')
  for (const saved of ['preferred_order', 'subscription_only', 'task_based']) expect(offered(saved, false)).toContain(saved)
})
