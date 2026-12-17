import { expect, test } from 'bun:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'

const { OverallProgress } = await import('./OverviewRuns')
const render = (states) => renderToStaticMarkup(createElement(OverallProgress, { states }))

test('overall progress counts finished runs and names the working ones', () => {
  const html = render(['completed', 'running', 'failed', 'running'])
  expect(html).toContain('2 of 4 finished · 2 working')
  expect(html).toContain('50%')
  expect(html).toContain('aria-valuenow="2"')
})

test('overall progress says all done or flags failures once nothing runs', () => {
  expect(render(['completed', 'completed'])).toContain('All done')
  expect(render(['completed', 'failed'])).toContain('All finished · 1 failed')
  expect(render([])).toBe('')
})

test('overall progress weights a running run by its plan share', () => {
  const html = renderToStaticMarkup(createElement(OverallProgress, { states: ['completed', 'running'], fractions: [undefined, 0.5] }))
  expect(html).toContain('75%')
  expect(html).toContain('1 of 2 finished · 1 working')
})

test('plan bar fills to the done share and names the current step', async () => {
  const { PlanBar } = await import('./OverviewRuns')
  const html = renderToStaticMarkup(createElement(PlanBar, { progress: { done: 3, total: 7, current: 'Wire the ring' } }))
  expect(html).toContain('width:43%')
  expect(html).toContain('>3/7<')
  expect(html).toContain('Wire the ring')
})
