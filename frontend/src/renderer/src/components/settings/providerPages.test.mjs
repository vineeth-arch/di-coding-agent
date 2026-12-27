import { beforeEach, expect, test } from 'bun:test'
import { loadComponent, render } from './testRender.mjs'

let saved
let data
const api = {
  fetchDIProviders: () => {},
  fetchDIFailoverPolicy: () => {},
  testDIProvider: () => {},
  setDIProviderPolicy: (id, body) => saved.push(['provider', id, body]),
  saveDIFailoverPolicy: (body) => saved.push(['routing', body]),
}
const stubs = {
  '@tanstack/react-query': {
    useQuery: ({ queryKey }) => ({ data: data[queryKey[0]] }),
    useMutation: ({ mutationFn }) => ({ mutate: (value) => void mutationFn(value) }),
    useQueryClient: () => ({}),
  },
  '@/lib/api/dicoding': api,
  '@/components/ui/toast': { useToast: () => () => {} },
  '@/components/ui/Button': { Button: (props) => props.children },
  '@/components/ui/Switch': { Switch: () => null },
}
const { ProviderPolicies } = await loadComponent('./ProviderPolicies.tsx', stubs)
const { FailoverSettings } = await loadComponent('./FailoverSettings.tsx', { ...stubs, './sections': { useShowAdvancedPages: () => [false] } })

const provider = (id, label, more = {}) => ({ id, label, mode: 'subscription', enabled: true, paid_api: false, paid_api_enabled: false, preferred_order: 1, capabilities: [], models: [], health: 'ready', ...more })
const policy = { mode: 'auto_safe_fallback', preferred_order: ['codex', 'claude'], subscription_only: true, paid_api_enabled: false, stopped: false }

beforeEach(() => {
  saved = []
  data = {
    'di-providers': { providers: [provider('claude', 'Claude'), provider('codex', 'Codex'), provider('openrouter', 'OpenRouter', { enabled: false, paid_api: true })] },
    'di-failover-policy': policy,
  }
})

test('up and down save the order automatic switching reads', () => {
  const ui = render(ProviderPolicies)
  ui.control('Move Claude up').onClick()
  expect(saved).toEqual([['routing', { ...policy, preferred_order: ['claude', 'codex'] }]])
})

test('the enabled switch and the paid switch each save only their own change, and paid starts off', () => {
  const ui = render(ProviderPolicies)
  ui.control('Use Claude for automatic switching').onChange(false)
  const paid = ui.elements.filter((e) => e.type === 'input' && e.props.type === 'checkbox')
  expect(paid).toHaveLength(1)
  expect(paid[0].props.checked).toBe(false)
  paid[0].props.onChange({ target: { checked: true } })
  expect(saved).toEqual([
    ['provider', 'claude', { enabled: false, paid_api_enabled: false, preferred_order: 1 }],
    ['provider', 'openrouter', { enabled: false, paid_api_enabled: true, preferred_order: 1 }],
  ])
})

// Automatic switching never moves a thread to a paid API, so these would change nothing.
test('a paid API provider has no order or automatic-switching control', () => {
  const ui = render(ProviderPolicies)
  expect(() => ui.control('Use OpenRouter for automatic switching')).toThrow()
  expect(() => ui.control('Move OpenRouter up')).toThrow()
})

test('pause, mode, early switching and continuing after a reset save the routing policy; the inert paid filter is not shown', () => {
  const ui = render(FailoverSettings)
  const inputs = ui.elements.filter((e) => e.type === 'input')
  expect(inputs).toHaveLength(2)
  inputs[0].props.onChange({ target: { checked: true } })
  expect(inputs[1].props.checked).toBe(true)
  inputs[1].props.onChange({ target: { checked: false } })
  ui.elements.find((e) => e.type === 'select').props.onChange({ target: { value: 'local_only' } })
  ui.elements.find((e) => e.props.variant === 'danger').props.onClick()
  expect(saved.map((s) => s[1])).toEqual([
    { ...policy, proactive_handoff: true },
    { ...policy, resume_after_reset: false },
    { ...policy, mode: 'local_only' },
    { ...policy, stopped: true },
  ])
})
