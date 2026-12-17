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
