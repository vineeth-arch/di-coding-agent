import { expect, test } from 'bun:test'
import { listedStudioTabs, studioSearch } from './studioTabs'

const ids = (tab, advanced) => listedStudioTabs(tab, advanced).map((t) => t.id)

test('rarely used Studio pages are listed only with advanced pages on', () => {
  expect(ids('privacy', false)).toEqual(['privacy', 'project', 'github'])
  expect(ids('privacy', true)).toEqual(['privacy', 'project', 'github', 'devstudio', 'recovery'])
})

test('a link to a hidden page opens it and keeps it listed', () => {
  const { tab } = studioSearch({ tab: 'recovery' })
  expect(tab).toBe('recovery')
  expect(ids(tab, false)).toContain('recovery')
})

test('the old /studio address and unknown tabs still open Studio', () => {
  expect(studioSearch({})).toEqual({})
  expect(studioSearch({ tab: 'nonsense' })).toEqual({})
})
