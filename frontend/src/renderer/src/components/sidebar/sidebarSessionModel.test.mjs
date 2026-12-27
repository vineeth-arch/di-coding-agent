import { describe, expect, test } from 'bun:test'
import {
  SESSION_PAGE_SIZE,
  applySessionDragOrder,
  orderProjects,
  sessionDisplayBlocks,
  sessionPage,
  sidebarSessionSections,
  nextSnoozeEnd,
  snoozeUntil,
} from './sidebarSessionModel'

function session(id, { space, pinned = false, parent, at = '2026-11-21T04:00:00Z' } = {}) {
  return {
    id,
    parent_id: parent,
    pinned,
    space_id: space,
    updated_at: at,
    last_attention_at: at,
  }
}

const ALPHA = { id: 'prj_alpha', name: 'Alpha' }
const BETA = { id: 'prj_beta', name: 'Beta' }

describe('sidebar session organization', () => {
  test('shows fifty recent sessions before exposing the remainder', () => {
    const sessions = Array.from({ length: 55 }, (_, index) => session(`session-${index}`))
    const { recentItems } = sidebarSessionSections(sessions)

    const page = sessionPage(recentItems, SESSION_PAGE_SIZE)

    expect(page.items).toHaveLength(50)
    expect(page.total).toBe(55)
  })

  test('keeps each recent child under its own parent despite interleaved attention times', () => {
    const sections = sidebarSessionSections([
      session('other', { at: '2026-11-21T04:06:00Z' }),
      session('copilot-child', { parent: 'copilot', at: '2026-11-21T04:05:00Z' }),
      session('rust-child', { parent: 'rust', at: '2026-11-21T04:14:00Z' }),
      session('copilot', { at: '2026-11-13T11:38:00Z' }),
      session('rust', { at: '2026-11-21T04:02:00Z' }),
    ])

    expect(sections.recentItems.map(({ session, child }) => [session.id, child])).toEqual([
      ['rust', false],
      ['rust-child', true],
      ['other', false],
      ['copilot', false],
      ['copilot-child', true],
    ])
  })

  test('files a thread and its children under the project named by the parent space_id', () => {
    const { groups, ungrouped } = sidebarSessionSections([
      session('parent', { space: BETA.id }),
      session('child', { space: ALPHA.id, parent: 'parent' }),
      { ...session('folder-only'), runtime_ref: { project_path: '/alpha', cwd: '/alpha' } },
    ], { projects: [ALPHA, BETA] })

    expect(groups.map((group) => [group.key, group.items.map(({ session, child }) => [session.id, child])])).toEqual([
      [ALPHA.id, []],
      [BETA.id, [['parent', false], ['child', true]]],
    ])
    expect(ungrouped.map((item) => item.session.id)).toEqual(['folder-only'])
  })

  test.each(['project', 'date', 'status', 'none'])('keeps pinned families together when grouped by %s', (groupBy) => {
    const { pinnedItems, recentItems, groups, ungrouped } = sidebarSessionSections([
      session('grandchild', { parent: 'child', at: '2026-11-21T04:14:00Z' }),
      session('pinned-child', { pinned: true, parent: 'recent' }),
      session('other-child', { parent: 'pinned', space: BETA.id }),
      session('recent', { space: BETA.id }),
      session('pinned', { pinned: true, space: ALPHA.id }),
      session('child', { parent: 'pinned' }),
      session('recent-child', { parent: 'recent' }),
    ], { projects: [ALPHA, BETA], groupBy })

    expect(pinnedItems.map(({ session, child }) => [session.id, child])).toEqual([
      ['pinned', false],
      ['child', true],
      ['grandchild', true],
      ['other-child', true],
      ['pinned-child', false],
    ])
    expect(recentItems.map(({ session, child }) => [session.id, child])).toEqual([
      ['recent', false],
      ['recent-child', true],
    ])
    const groupedRecent = [...groups.flatMap((group) => group.items), ...ungrouped]
    expect(groupedRecent.map(({ session }) => session.id)).toEqual(['recent', 'recent-child'])
  })

  test('keeps project expansion independent from the no-project page', () => {
    const projectID = 'ungrouped'
    const projectSessions = Array.from(
      { length: 55 },
      (_, index) => session(`project-${index}`, { space: projectID }),
    )
    const ungroupedSessions = Array.from(
      { length: 55 },
      (_, index) => session(`ungrouped-${index}`),
    )
    const sections = sidebarSessionSections(
      [session('pinned', { pinned: true }), ...projectSessions, ...ungroupedSessions],
      { projects: [{ id: projectID, name: 'Named project' }] },
    )

    const blocks = sessionDisplayBlocks(
      sections.groups,
      sections.ungrouped,
      new Set([projectID]),
      false,
      new Set(),
    )
    const project = blocks.find((block) => block.kind === 'project')
    const ungrouped = blocks.find((block) => block.kind === 'ungrouped')

    expect(sections.pinnedItems.map((entry) => entry.session.id)).toEqual(['pinned'])
    expect(project?.items).toHaveLength(55)
    expect(ungrouped?.items).toHaveLength(5)
    expect(new Set(blocks.map((block) => block.key)).size).toBe(blocks.length)
  })

  test('shows five conversations per folder and expands only the requested folder', () => {
    const groups = ['physicslab', 'jaz'].map((key) => ({
      key,
      label: key,
      items: Array.from({ length: 12 }, (_, index) => ({ session: session(`${key}-${index}`), child: false })),
    }))
    const initial = sessionDisplayBlocks(groups, [], new Set(), false, new Set())

    expect(initial.map((block) => block.items.length)).toEqual([5, 5])
    expect(initial[0].items.map((entry) => entry.session.id)).toEqual([
      'physicslab-0', 'physicslab-1', 'physicslab-2', 'physicslab-3', 'physicslab-4',
    ])

    const expanded = sessionDisplayBlocks(groups, [], new Set(['physicslab']), false, new Set())
    expect(expanded.map((block) => block.items.length)).toEqual([12, 5])
  })

  test.each([
    '2026-10-07T12:00:00Z',
    '2026-10-05T12:00:00Z',
    '2026-10-01T12:00:00Z',
  ])('keeps every project above Recents with ungrouped activity at %s', (at) => {
    const sections = sidebarSessionSections([
      session('alpha', { space: ALPHA.id, at: '2026-10-06T12:00:00Z' }),
      session('beta', { space: BETA.id, at: '2026-10-04T12:00:00Z' }),
      session('recent', { at }),
    ], { projects: [ALPHA, BETA] })

    for (const order of [null, ['project:prj_beta', 'ungrouped', 'project:prj_alpha']]) {
      const groups = applySessionDragOrder(sections.groups, order)
      const blocks = sessionDisplayBlocks(groups, sections.ungrouped, new Set(), false, new Set())

      expect(blocks.map((block) => block.key)).toEqual(
        order ? ['project:prj_beta', 'project:prj_alpha', 'ungrouped'] : ['project:prj_alpha', 'project:prj_beta', 'ungrouped'],
      )
    }
  })

  test('preserves project drag order independently of the no-project block', () => {
    const groups = [
      { key: '/alpha', label: 'Alpha', items: [] },
      { key: '/beta', label: 'Beta', items: [] },
    ]

    const ordered = applySessionDragOrder(groups, ['project:/beta', 'ungrouped', 'project:/alpha'])

    expect(ordered.map((group) => group.key)).toEqual(['/beta', '/alpha'])
  })

  test('orders projects by the saved order, then the server order, whatever a legacy star says', () => {
    const projects = [
      { id: 'a', name: 'A' },
      { id: 'b', name: 'B', starred: true },
      { id: 'c', name: 'C' },
      { id: 'd', name: 'D', starred: false },
      { id: 'e', name: 'E', starred: true },
    ]

    expect(orderProjects(projects, []).map((project) => project.id)).toEqual(['a', 'b', 'c', 'd', 'e'])
    expect(orderProjects(projects, ['d', 'e', 'c']).map((project) => project.id)).toEqual(['d', 'e', 'c', 'a', 'b'])
  })
})


test('keeps saved projects visible even when they have no unpinned sessions, and hides empty ones when filtered', () => {
  const projects = [
    { id: 'empty', name: 'Empty' },
    { id: 'pinned', name: 'Pinned only' },
    { id: 'active', name: 'Active' },
  ]
  const sessions = [session('pinned', { space: 'pinned', pinned: true }), session('thread', { space: 'active' })]
  const sections = sidebarSessionSections(sessions, { projects })
  expect(sections.groups.map((group) => [group.key, group.items.length])).toEqual([
    ['empty', 0],
    ['pinned', 0],
    ['active', 1],
  ])
  const blocks = sessionDisplayBlocks(sections.groups, [], new Set(), false, new Set())
  expect(blocks.map((block) => block.key)).toEqual(['project:empty', 'project:pinned', 'project:active'])
  expect(sections.pinnedItems.map((entry) => entry.session.id)).toEqual(['pinned'])
  expect(sidebarSessionSections([], { projects }).groups.map((group) => [group.key, group.items.length])).toEqual([
    ['empty', 0],
    ['pinned', 0],
    ['active', 0],
  ])

  expect(sidebarSessionSections(sessions, { projects, show: 'unread' }).groups).toEqual([])

  const removed = sidebarSessionSections(sessions, { projects: projects.filter((project) => project.id !== 'active') })
  expect(removed.groups.map((group) => group.key)).toEqual(['empty', 'pinned'])
  expect(removed.ungrouped.map((entry) => entry.session.id)).toEqual(['thread'])
})

describe('sidebar grouping, sorting, and filtering', () => {
  test('supports Date and Status grouping, Created sorting, and Show filters', () => {
    const now = new Date('2026-11-25T12:00:00Z')
    const sessions = [
      { id: 'run', status: 'running', backend: 'cloud', created_at: '2026-11-20T10:00:00Z', updated_at: '2026-11-25T11:00:00Z', last_attention_at: '2026-11-25T11:00:00Z' },
      { id: 'unread', status: 'idle', unread: true, backend: 'local', created_at: '2026-11-24T10:00:00Z', updated_at: '2026-11-24T11:00:00Z', last_attention_at: '2026-11-24T11:00:00Z' },
      { id: 'old', status: 'idle', backend: 'cloud', created_at: '2026-10-01T10:00:00Z', updated_at: '2026-10-01T10:00:00Z', last_attention_at: '2026-10-01T10:00:00Z' },
    ]

    const byDate = sidebarSessionSections(sessions, { groupBy: 'date', now })
    expect(byDate.groups.map((g) => [g.label, g.items.map((i) => i.session.id)])).toEqual([
      ['Today', ['run']],
      ['Yesterday', ['unread']],
      ['Older', ['old']],
    ])

    const byStatus = sidebarSessionSections(sessions, { groupBy: 'status' })
    expect(byStatus.groups.map((g) => [g.label, g.items.map((i) => i.session.id)])).toEqual([
      ['Running', ['run']],
      ['Unread', ['unread']],
      ['Idle', ['old']],
    ])

    const byCreated = sidebarSessionSections(sessions, { groupBy: 'none', sortBy: 'created' })
    expect(byCreated.recentItems.map((i) => i.session.id)).toEqual(['unread', 'run', 'old'])

    const onlyUnread = sidebarSessionSections(sessions, { groupBy: 'none', show: 'unread' })
    expect(onlyUnread.recentItems.map((i) => i.session.id)).toEqual(['unread'])

    const onlyActive = sidebarSessionSections(sessions, { groupBy: 'none', show: 'active' })
    expect(onlyActive.recentItems.map((i) => i.session.id)).toEqual(['run', 'unread'])
  })
})

test('groups by mark, most urgent first with Done last, and the Not done filter hides Done', () => {
  const marked = (id, user_mark) => ({ ...session(id), user_mark })
  const sessions = [marked('a', 'done'), marked('b', 'blocked'), marked('c', ''), marked('d', 'in_progress'), marked('e', 'review')]

  const byMark = sidebarSessionSections(sessions, { groupBy: 'mark' })
  expect(byMark.groups.map((group) => group.label)).toEqual(['Blocked', 'Needs review', 'In progress', 'Unmarked', 'Done'])

  const notDone = sidebarSessionSections(sessions, { groupBy: 'none', show: 'unfinished' })
  expect(notDone.ungrouped.map((item) => item.session.id).sort()).toEqual(['b', 'c', 'd', 'e'])

  const doneOnly = sidebarSessionSections(sessions, { groupBy: 'none', show: 'done' })
  expect(doneOnly.ungrouped.map((item) => item.session.id)).toEqual(['a'])
})

const NOW = new Date('2026-12-20T12:00:00Z')
const HOUR = 3_600_000
const later = NOW.getTime() + HOUR

function thread(id, extra = {}) {
  const at = extra.at ?? '2026-12-20T10:00:00Z'
  return { id, status: 'idle', updated_at: at, created_at: at, last_attention_at: at, ...extra }
}

const shown = (sessions, options = {}) => {
  const { pinnedItems, recentItems } = sidebarSessionSections(sessions, { groupBy: 'none', now: NOW, ...options })
  return [...pinnedItems, ...recentItems].map((item) => item.session.id)
}

describe('snooze', () => {
  test('hides a snoozed thread, pinned or not, with its children, until its time', () => {
    const sessions = [
      thread('parent', { snoozed_until_ms: later }),
      thread('child', { parent_id: 'parent' }),
      thread('pin', { pinned: true, snoozed_until_ms: later }),
      thread('plain'),
    ]
    expect(shown(sessions)).toEqual(['plain'])
    expect(shown(sessions, { now: new Date(later) }).sort()).toEqual(['child', 'parent', 'pin', 'plain'])
    expect(nextSnoozeEnd(sessions, NOW)).toBe(later)
    expect(nextSnoozeEnd(sessions, new Date(later))).toBeUndefined()
  })

  test.each([
    ['running', { status: 'running' }, {}],
    ['unread', { unread: true }, {}],
    ['open', {}, { openId: 'target' }],
  ])('never hides a %s thread, nor the parent of one', (_, state, options) => {
    const own = [thread('target', { snoozed_until_ms: later, ...state })]
    expect(shown(own, options)).toEqual(['target'])
    const family = [
      thread('parent', { snoozed_until_ms: later }),
      thread('mid', { parent_id: 'parent' }),
      thread('target', { parent_id: 'mid', ...state }),
    ]
    expect(shown(family, options)).toEqual(['parent', 'mid', 'target'])
  })

  test('a snoozed child leaves without its parent', () => {
    expect(shown([thread('parent'), thread('child', { parent_id: 'parent', snoozed_until_ms: later })])).toEqual(['parent'])
  })

  test('the Snoozed filter lists what is snoozed, children included', () => {
    const sessions = [thread('parent', { snoozed_until_ms: later }), thread('child', { parent_id: 'parent' }), thread('plain')]
    expect(shown(sessions, { show: 'snoozed' })).toEqual(['parent', 'child'])
  })

  test('a thread that wakes sorts as if active at that moment', () => {
    const sessions = [
      thread('newer'),
      thread('woken', { at: '2026-12-01T10:00:00Z', snoozed_until_ms: NOW.getTime() - HOUR }),
    ]
    expect(shown(sessions)).toEqual(['woken', 'newer'])
    expect(shown(sessions, { sortBy: 'created' })).toEqual(['newer', 'woken'])
  })

  test('picks local calendar times, across a daylight-saving change', () => {
    const zone = process.env.TZ
    process.env.TZ = 'Europe/London'
    try {
      // Clocks go forward on Sunday 28 March 2027.
      const saturday = new Date(2027, 2, 27, 12, 30)
      expect(new Date(snoozeUntil('tomorrow', saturday)).toISOString()).toBe('2027-03-28T08:00:00.000Z')
      expect(new Date(snoozeUntil('week', saturday)).toISOString()).toBe('2027-03-29T08:00:00.000Z')
      expect(snoozeUntil('later', saturday) - saturday.getTime()).toBe(3 * HOUR)
      const monday = new Date(2027, 2, 29, 8)
      expect(new Date(snoozeUntil('week', monday)).toISOString()).toBe('2027-04-05T08:00:00.000Z')
    } finally {
      if (zone === undefined) delete process.env.TZ
      else process.env.TZ = zone
    }
  })
})

describe('tuck away finished chats', () => {
  const old = '2026-12-01T10:00:00Z'
  const finished = (sessions, options = {}) =>
    sidebarSessionSections(sessions, { groupBy: 'none', now: NOW, tuck: true, ...options })
      .finishedItems.map((item) => item.session.id)

  test('moves Done and week-old chats out of the list, only when on', () => {
    const sessions = [thread('done', { user_mark: 'done' }), thread('old', { at: old }), thread('fresh')]
    expect(finished(sessions)).toEqual(['done', 'old'])
    expect(shown(sessions, { tuck: true })).toEqual(['fresh'])
    expect(finished(sessions, { tuck: false })).toEqual([])
    expect(finished(sessions, { show: 'done' })).toEqual([])
  })

  test.each([
    ['running', { status: 'running' }, {}],
    ['failed', { status: 'error' }, {}],
    ['unread', { unread: true }, {}],
    ['pinned', { pinned: true }, {}],
    ['open', {}, { openId: 'target' }],
    ['just woken', { snoozed_until_ms: NOW.getTime() - HOUR }, {}],
  ])('keeps a %s chat, and the family of one', (_, state, options) => {
    const family = [thread('parent', { at: old }), thread('target', { at: old, parent_id: 'parent', ...state })]
    expect(finished(family, options)).toEqual([])
    expect(shown(family, { tuck: true, ...options }).sort()).toEqual(['parent', 'target'])
  })

  test('moves a family together: all finished, or a Done parent', () => {
    const family = (parent, child) => [thread('parent', parent), thread('child', { parent_id: 'parent', ...child })]
    expect(finished(family({ at: old }, { at: old }))).toEqual(['parent', 'child'])
    expect(finished(family({ user_mark: 'done' }, {}))).toEqual(['parent', 'child'])
    expect(finished(family({ at: old }, {}))).toEqual([])
    expect(finished(family({}, { at: old }))).toEqual([])
  })
})
