import { expect, test } from 'bun:test'
import { loadComponent, render } from './testRender.mjs'

let cost
const real = await loadComponent('../studio/panelUtils.ts', {})
const { useMoney } = await loadComponent('./useMoney.ts', {
  '@/components/studio/panelUtils': real,
  '@/lib/usageCost': await loadComponent('../../lib/usageCost.ts', {}),
  '@tanstack/react-query': { useQuery: () => ({ data: cost }) },
  '@/lib/api/dicoding': { fetchSpendCost: () => {} },
})
const amount = (usd) => render(() => useMoney()(usd)).html

test('dollar figures are shown in rupees at the backend rate', () => {
  cost = { rate: { usd_inr: 90 } }
  expect(amount(2000)).toBe('₹1,80,000.00')
})

test('without a rate the figure stays in dollars rather than inventing one', () => {
  cost = undefined
  expect(amount(2)).toBe('$2.00')
})
