import { expect, test } from 'bun:test'

const { entriesProgress, planProgress, progressTitle } = await import('./threadProgress')

test('planProgress reads the newest plan and its first open step', () => {
  const activity = {
    plans: [
      { markdown: '- [x] Read code\n- [ ] Write the fix\n- [ ] Test', done: 1, total: 3 },
      { markdown: '- [ ] Old plan', done: 0, total: 1 },
    ],
  }
  expect(planProgress(activity)).toEqual({ done: 1, total: 3, current: 'Write the fix' })
  expect(progressTitle(planProgress(activity))).toBe('1/3 · Write the fix')
  expect(planProgress({ plans: [] })).toBeNull()
  expect(planProgress(undefined)).toBeNull()
})

test('entriesProgress prefers the step in progress over the first open one', () => {
  const entries = [
    { content: 'A', status: 'completed' },
    { content: 'B', status: 'pending' },
    { content: 'C', status: 'in_progress' },
  ]
  expect(entriesProgress(entries)).toEqual({ done: 1, total: 3, current: 'C' })
  expect(entriesProgress([{ content: 'A', status: 'done' }])).toEqual({ done: 1, total: 1, current: undefined })
  expect(entriesProgress([])).toBeNull()
})
