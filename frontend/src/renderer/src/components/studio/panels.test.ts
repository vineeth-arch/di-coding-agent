// bun:test has no types in this project; run with `bun test`.
// @ts-expect-error untyped module
import { describe, expect, test } from 'bun:test'
import { alertTone, costLabel, formatINR, healthSummary, isConflict, parseLimit, suiteCounts } from './panelUtils'

describe('formatINR', () => {
  test('uses rupee sign and Indian grouping', () => {
    expect(formatINR(123456.5)).toBe('₹1,23,456.50')
    expect(formatINR(1234567)).toBe('₹12,34,567.00')
    expect(formatINR(0)).toBe('₹0.00')
  })
  test('unknown amounts render a dash', () => {
    expect(formatINR(null)).toBe('—')
    expect(formatINR(undefined)).toBe('—')
    expect(formatINR(Number.NaN)).toBe('—')
  })
})

describe('costLabel', () => {
  test('labels estimate, reported, partial, unknown', () => {
    expect(costLabel({ known: true, label: 'estimate' })).toBe('estimate')
    expect(costLabel({ known: true, label: 'reported' })).toBe('reported')
    expect(costLabel({ known: true, label: 'estimate', partial: true })).toBe('estimate, partial')
    expect(costLabel({ known: false })).toBe('unpriced')
  })
})

describe('parseLimit', () => {
  test('blank is unset, numbers pass, junk is invalid', () => {
    expect(parseLimit('  ')).toBeNull()
    expect(parseLimit('1500.5')).toBe(1500.5)
    expect(parseLimit('-1')).toBe('invalid')
    expect(parseLimit('abc')).toBe('invalid')
  })
})

describe('misc mapping', () => {
  test('alertTone highlights exceeded', () => {
    expect(alertTone('exceeded')).toContain('danger')
    expect(alertTone('ok')).not.toContain('danger')
  })
  test('healthSummary', () => {
    expect(healthSummary({ ok: true, latency_ms: 42 })).toBe('healthy, 42 ms')
    expect(healthSummary({ ok: false, latency_ms: 9, error_class: 'timeout', error: 'slow' })).toBe('timeout: slow, 9 ms')
  })
  test('suiteCounts and isConflict', () => {
    expect(suiteCounts({ passed: 3, failed: 1, skipped: 0 })).toBe('3 passed, 1 failed, 0 skipped')
    expect(isConflict({ status: 409 })).toBe(true)
    expect(isConflict(new Error('x'))).toBe(false)
  })
})
