// bun:test has no types in this project; run with `bun test`.
// @ts-expect-error untyped module
import { describe, expect, test } from 'bun:test'
import {
  alertAmount, alertTone, buildLimitsPatch, costLabel, formatINR, friendlyError, healthSummary,
  isConflict, isNoFolder, parseLimit, suiteCounts, tokenSaveOutcome, tokenUpdateBody, validProjectId,
} from './panelUtils'

describe('formatINR', () => {
  test('uses rupee sign and Indian grouping', () => {
    expect(formatINR(123456.5)).toBe('₹1,23,456.50')
    expect(formatINR(1234567)).toBe('₹12,34,567.00')
    expect(formatINR(0)).toBe('₹0.00')
  })
  test('unknown amounts render a dash', () => {
    expect(formatINR(null)).toBe('unknown')
    expect(formatINR(undefined)).toBe('unknown')
    expect(formatINR(Number.NaN)).toBe('unknown')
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
    expect(parseLimit('1.234')).toBe('invalid')
    expect(parseLimit('1e3')).toBe('invalid')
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

describe('limits merge', () => {
  test('blank becomes 0, untouched is omitted', () => {
    expect(buildLimitsPatch('', null)).toEqual({ body: { daily_inr: 0 } })
    expect(buildLimitsPatch(null, '500')).toEqual({ body: { monthly_inr: 500 } })
    expect(buildLimitsPatch('10', '20.5')).toEqual({ body: { daily_inr: 10, monthly_inr: 20.5 } })
  })
  test('nothing changed or invalid input errors', () => {
    expect('error' in buildLimitsPatch(null, null)).toBe(true)
    expect('error' in buildLimitsPatch('x', null)).toBe(true)
  })
})

describe('alertAmount', () => {
  test('partial gets a lower-bound prefix, unknown hides the amount', () => {
    expect(alertAmount({ state: 'warn', partial: true, spent_inr: 1000 })).toBe('≥₹1,000.00')
    expect(alertAmount({ state: 'ok', spent_inr: 5 })).toBe('₹5.00')
    expect(alertAmount({ state: 'unknown', partial: true, spent_inr: 5 })).toBe('unknown')
  })
})

describe('error mapping', () => {
  test('server codes become readable text', () => {
    expect(friendlyError(new Error('qa_run_in_progress'))).toContain('already in progress')
    expect(friendlyError(new Error('registry_unavailable'))).toContain('unavailable')
    expect(friendlyError(new Error('registry_schema_mismatch'))).toContain('does not understand')
    expect(friendlyError(new Error('project_not_found'))).toContain('could not be found')
    expect(friendlyError(new Error('projects_unavailable'))).toContain('unavailable')
    expect(friendlyError(new Error('boom'))).toBe('boom')
    expect(isNoFolder(new Error('project_has_no_folder'))).toBe(true)
  })
})

describe('token save', () => {
  test('uses the snapshot value and line as old', () => {
    const snap = { file: 'a.css', name: '--x', selector: ':root', line: 7, value: '#fff' }
    expect(tokenUpdateBody(snap, '#000')).toEqual({ file: 'a.css', name: '--x', selector: ':root', line: 7, oldValue: '#fff', newValue: '#000' })
  })
  test('409 reloads with a notice, other errors do not', () => {
    const o = tokenSaveOutcome({ status: 409 })
    expect(o.reload).toBe(true)
    expect(o.notice).toContain('changed')
    expect(tokenSaveOutcome(new Error('x'))).toEqual({ reload: false, notice: null })
  })
})

describe('validProjectId', () => {
  test('clears ids missing from the list, keeps while loading', () => {
    expect(validProjectId('a', [{ id: 'a' }])).toBe('a')
    expect(validProjectId('a', [{ id: 'b' }])).toBe('')
    expect(validProjectId('a', undefined)).toBe('a')
  })
})
