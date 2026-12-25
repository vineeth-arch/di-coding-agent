// bun:test has no types in this project; run with `bun test`.
// @ts-expect-error untyped module
import { describe, expect, test } from 'bun:test'
import { githubError, hasQAFailures, parseNumber, safeHttpUrl, validRepo } from './panelUtils'
import { loadSeen, pendingNotices, saveSeen } from './spendNotifier'

type A = Parameters<typeof pendingNotices>[0]
const alert = (state: string, spent = 412, limit = 500, period = '2026-12-25') =>
  ({ period, limit_inr: limit, spent_inr: spent, percent: (spent / limit) * 100, state, label: '' })
const alerts = (daily: ReturnType<typeof alert>, monthly = alert('none', 0, 0)) => ({ daily, monthly }) as unknown as A

describe('pendingNotices', () => {
  test('warn produces an INR notice', () => {
    const [n] = pendingNotices(alerts(alert('warn')), new Set())
    expect(n.body).toBe('Daily spend ₹412.00 of ₹500.00 (82%)')
  })
  test('ok, none and unknown are silent', () => {
    for (const s of ['ok', 'none', 'unknown']) expect(pendingNotices(alerts(alert(s)), new Set())).toEqual([])
  })
  test('no limits is silent even if state is warn', () => {
    expect(pendingNotices(alerts(alert('warn', 5, 0)), new Set())).toEqual([])
  })
  test('same period and state is not repeated; escalation is', () => {
    const seen = new Set<string>()
    const first = pendingNotices(alerts(alert('warn')), seen)
    first.forEach((n) => seen.add(n.key))
    expect(pendingNotices(alerts(alert('warn')), seen)).toEqual([])
    expect(pendingNotices(alerts(alert('exceeded', 520)), seen)).toHaveLength(1)
    expect(pendingNotices(alerts(alert('warn', 412, 500, '2026-12-26')), seen)).toHaveLength(1)
  })
  test('null/undefined alerts are silent', () => {
    expect(pendingNotices(undefined, new Set())).toEqual([])
  })
})

describe('seen storage', () => {
  test('round trips and tolerates junk', () => {
    const m = new Map<string, string>()
    const store = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) }
    saveSeen(store, new Set(['a']))
    expect([...loadSeen(store)]).toEqual(['a'])
    m.set('di.spendAlerts.seen', '{bad')
    expect(loadSeen(store).size).toBe(0)
  })
})

describe('github helpers', () => {
  test('validRepo / parseNumber', () => {
    expect(validRepo('acme/web')).toBe(true)
    expect(validRepo('acme')).toBe(false)
    expect(validRepo('a/b/c')).toBe(false)
    expect(parseNumber('#12')).toBe(12)
    expect(parseNumber('0')).toBeNull()
    expect(parseNumber('x1')).toBeNull()
  })
  test('githubError maps statuses', () => {
    const e = (status: number, message: string) => Object.assign(new Error(message), { status })
    expect(githubError(e(401, 'gh not logged in'))).toContain('gh auth login')
    expect(githubError(e(404, 'issue not found'))).toBe('Not found. issue not found')
    expect(githubError(e(409, 'worktree dirty'))).toBe('Conflict. worktree dirty')
    expect(githubError(e(415, 'Content-Type must be application/json'))).toContain('Content-Type')
    expect(githubError(new Error('boom'))).toBe('boom')
  })
})

describe('hasQAFailures', () => {
  test('detects failed suites', () => {
    expect(hasQAFailures({ suites: [{ status: 'passed', failed: 0 }] })).toBe(false)
    expect(hasQAFailures({ suites: [{ status: 'passed', failed: 2 }] })).toBe(true)
    expect(hasQAFailures({ suites: [{ status: 'error', failed: 0 }] })).toBe(true)
    expect(hasQAFailures(undefined)).toBe(false)
  })
})

describe('safeHttpUrl', () => {
  test('allows http(s) only', () => {
    expect(safeHttpUrl('https://github.com/a/b')).toBe('https://github.com/a/b')
    expect(safeHttpUrl('http://x.test')).toBe('http://x.test')
    expect(safeHttpUrl('javascript:alert(1)')).toBeNull()
    expect(safeHttpUrl('file:///etc/passwd')).toBeNull()
    expect(safeHttpUrl('not a url')).toBeNull()
    expect(safeHttpUrl(undefined)).toBeNull()
  })
  test('non-finite percent does not print NaN', () => {
    const a = { daily: { period: 'd', limit_inr: 500, spent_inr: 600, percent: Number.NaN, state: 'exceeded', label: '' }, monthly: { period: 'm', limit_inr: 0, spent_inr: 0, percent: 0, state: 'none', label: '' } }
    expect(pendingNotices(a as never, new Set())[0].body).toContain('(0%)')
  })
})
