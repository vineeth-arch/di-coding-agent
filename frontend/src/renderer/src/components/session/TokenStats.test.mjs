import { expect, mock, test } from 'bun:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

mock.module('@/components/ui/Popover', () => ({
  Popover: ({ children }) => createElement('div', null, children),
}))
let quotaData
mock.module('@tanstack/react-query', () => ({
  useQuery: () => ({ data: quotaData, isPending: !quotaData, isError: false }),
}))
mock.module('@/lib/models', () => ({
  useContextWindow: () => 1_000_000,
}))

const render = async (usage) => {
  const { TokenStats } = await import('./TokenStats')
  return renderToStaticMarkup(createElement(TokenStats, { session: { usage } }))
}

// Backend fixture: a first turn that cached most of what it sent
// (TestUsageFromRawReadsClaudeAgentPromptResult). Everything here is new
// content, so Input is the whole 23.51k -- not the 6.09k full-rate tail.
test('input counts cache writes, because written tokens are new content', async () => {
  const html = await render({
    input_tokens: 23_514,
    cached_input_tokens: 0,
    cached_write_tokens: 17_424,
    output_tokens: 15,
  })

  expect(html).toContain('23.51k')
  expect(html).not.toContain('6.09k')
})

test('input excludes cache reads, so a long cached thread shows what it actually sent', async () => {
  const html = await render({
    input_tokens: 16_055_720,
    cached_input_tokens: 15_540_000,
    cached_write_tokens: 515_560,
    output_tokens: 168_880,
    context_tokens: 338_410,
  })

  // 16,055,720 - 15,540,000 = 515,720 new tokens across the thread.
  expect(html).toContain('515.72k')
  // Neither the uncached-tail reading (160) nor the raw inclusive one (16.06M).
  expect(html).not.toContain('>160<')
  expect(html).not.toContain('16.06M')
  // Activity total counts new input plus output.
  expect(html).toContain('684.60k')
  expect(html).toContain('Cache write counts inside Input.')
})

test('shows live session and weekly limits for the session agent', async () => {
  quotaData = {
    codexbar_available: true,
    providers: [
      {
        provider: 'claude',
        session: { label: 'Session', remaining_percent: 87, window_minutes: 300, reset_countdown: '4h 20m' },
        weekly: { label: 'Weekly', remaining_percent: 48, reset_countdown: '5d 15h' },
        extra: [{ label: 'Fable only', remaining_percent: 80 }],
      },
    ],
  }
  const { TokenStats } = await import('./TokenStats')
  const html = renderToStaticMarkup(
    createElement(TokenStats, { session: { usage: { input_tokens: 10 }, runtime_ref: { agent: 'claude' } } }),
  )
  expect(html).toContain('Session (5h)')
  expect(html).toContain('87% left')
  expect(html).toContain('48% left')
  expect(html).toContain('Fable only')
  expect(html).toContain('Resets in 5d 15h')
  quotaData = undefined
})

test('chip reads the lowest limit left; warnings fire once per crossing', async () => {
  quotaData = {
    codexbar_available: true,
    providers: [{ provider: 'claude', alert: 'ok', session: { label: 'Session', remaining_percent: 87 }, weekly: { label: 'Weekly', remaining_percent: 18 } }],
  }
  const { lowestLeft, leftTone, limitWarning } = await import('./TokenStats')
  expect(lowestLeft(quotaData.providers[0])).toBe(18)
  expect(lowestLeft(undefined)).toBeUndefined()
  expect([leftTone(80), leftTone(30), leftTone(10)]).toEqual(['bg-ok', 'bg-running', 'bg-danger'])
  expect(limitWarning(undefined, 'notice')).toEqual({ warn: true, store: 'notice' })
  expect(limitWarning('notice', 'notice')).toBeNull()
  expect(limitWarning('notice', 'handoff')).toEqual({ warn: true, store: 'handoff' })
  expect(limitWarning('handoff', 'ok')).toEqual({ warn: false, store: 'ok' })
  expect(limitWarning('ok', 'unknown')).toBeNull()
  quotaData = undefined
})
