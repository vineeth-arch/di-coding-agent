import type { Project } from '@/lib/api/projects'
import type { Session } from '@/lib/api/types'

export const SESSION_PAGE_SIZE = 50
const PROJECT_SESSION_LIMIT = 5
const UNTOUCHED_MS = 7 * 24 * 60 * 60 * 1000
const UNGROUPED_BLOCK_KEY = 'ungrouped'
export type SessionBlockKey = `project:${string}` | typeof UNGROUPED_BLOCK_KEY

export type SidebarGroupBy = 'project' | 'date' | 'status' | 'mark' | 'none'
export type SidebarSortBy = 'updated' | 'created'
export type SidebarShowFilter = 'all' | 'active' | 'unread' | 'done' | 'unfinished' | 'snoozed'

export interface SidebarFilterOptions {
  projects?: Project[]
  groupBy?: SidebarGroupBy
  sortBy?: SidebarSortBy
  show?: SidebarShowFilter
  now?: Date
  // Move finished chats into their own list.
  tuck?: boolean
  // The thread on screen, which never leaves the list.
  openId?: string
}

export interface SessionListItem {
  session: Session
  child: boolean
}

export type SessionProjectGroup = {
  key: string
  label: string
  items: SessionListItem[]
  project?: Project
}

export type SessionSections = {
  pinnedItems: SessionListItem[]
  recentItems: SessionListItem[]
  groups: SessionProjectGroup[]
  ungrouped: SessionListItem[]
  finishedItems: SessionListItem[]
}

export type SessionDisplayBlock =
  | { kind: 'project'; key: `project:${string}`; group: SessionProjectGroup; items: SessionListItem[]; collapsed: boolean }
  | { kind: 'ungrouped'; key: typeof UNGROUPED_BLOCK_KEY; items: SessionListItem[]; total: number }

export function sessionProjectBlockKey(key: string): `project:${string}` {
  return `project:${key}`
}

function withLocalChildState(items: SessionListItem[]): SessionListItem[] {
  const ids = new Set(items.map((item) => item.session.id))
  return items.map((item) => ({
    ...item,
    child: item.child && Boolean(item.session.parent_id && ids.has(item.session.parent_id)),
  }))
}

// Chats group by their project; a child follows its parent.
function sessionsByProject(items: SessionListItem[], projects: Project[], keepEmpty: boolean) {
  const groups = new Map<string, SessionProjectGroup>(projects.map((project) => [
    project.id,
    { key: project.id, label: project.name, items: [], project },
  ]))
  const byID = new Map(items.map((item) => [item.session.id, item]))
  const ungrouped: SessionListItem[] = []
  for (const item of items) {
    const parent = item.child && item.session.parent_id ? byID.get(item.session.parent_id) : undefined
    const group = groups.get((parent ?? item).session.space_id ?? '')
    if (group) group.items.push(item)
    else ungrouped.push(item)
  }
  return {
    groups: [...groups.values()]
      .filter((group) => keepEmpty || group.items.length > 0)
      .map((group) => ({ ...group, items: withLocalChildState(group.items) })),
    ungrouped: withLocalChildState(ungrouped),
  }
}

export type SnoozeChoice = 'later' | 'tomorrow' | 'week'

// Calendar fields, not added hours, keep 9:00 at 9:00 across a clock change.
export function snoozeUntil(choice: SnoozeChoice, now: Date): number {
  if (choice === 'later') return now.getTime() + 3 * 60 * 60 * 1000
  const days = choice === 'tomorrow' ? 1 : (8 - now.getDay()) % 7 || 7
  return new Date(now.getFullYear(), now.getMonth(), now.getDate() + days, 9).getTime()
}

export const isSnoozed = (session: Pick<Session, 'snoozed_until_ms'>, now: Date) =>
  (session.snoozed_until_ms ?? 0) > now.getTime()

export function nextSnoozeEnd(sessions: Session[], now: Date): number | undefined {
  const ends = sessions.filter((session) => isSnoozed(session, now)).map((session) => session.snoozed_until_ms!)
  return ends.length ? Math.min(...ends) : undefined
}

// A snooze that ended counts as activity at the moment it ended.
function sessionTime(session: Session, sortBy: SidebarSortBy, now: Date): number {
  const raw = sortBy === 'created'
    ? (session.created_at || session.updated_at || session.last_attention_at)
    : (session.last_attention_at || session.updated_at)
  const ms = Date.parse(raw) || 0
  const woke = session.snoozed_until_ms ?? 0
  return sortBy === 'updated' && woke <= now.getTime() ? Math.max(ms, woke) : ms
}

function matchesShowFilter(session: Session, show: SidebarShowFilter): boolean {
  if (show === 'unread') return Boolean(session.unread)
  if (show === 'active') return session.status === 'running' || Boolean(session.unread)
  if (show === 'done') return session.user_mark === 'done'
  if (show === 'unfinished') return session.user_mark !== 'done'
  return true
}

function sessionChildren(sessions: Session[]): Map<string, Session[]> {
  const children = new Map<string, Session[]>()
  for (const session of sessions) {
    const parent = session.parent_id
    if (!parent || parent === session.id) continue
    const siblings = children.get(parent)
    if (siblings) siblings.push(session)
    else children.set(parent, [session])
  }
  return children
}

function groupSessionsForDisplay(sessions: Session[], sortBy: SidebarSortBy, now: Date): SessionListItem[] {
  const ids = new Set(sessions.map((session) => session.id))
  const children = sessionChildren(sessions)
  const roots = sessions.filter((session) => !session.parent_id || session.parent_id === session.id || !ids.has(session.parent_id))

  const groupTimes = new Map<string, number>()
  const groupTime = (session: Session, visiting = new Set<string>()): number => {
    const cached = groupTimes.get(session.id)
    if (cached !== undefined) return cached
    if (visiting.has(session.id)) return sessionTime(session, sortBy, now)

    visiting.add(session.id)
    let latest = sessionTime(session, sortBy, now)
    for (const child of children.get(session.id) ?? []) {
      latest = Math.max(latest, groupTime(child, visiting))
    }
    visiting.delete(session.id)
    groupTimes.set(session.id, latest)
    return latest
  }

  const compareGroups = (a: Session, b: Session): number =>
    groupTime(b) - groupTime(a) || sessionTime(b, sortBy, now) - sessionTime(a, sortBy, now) || a.id.localeCompare(b.id)

  const ordered: SessionListItem[] = []
  const emitted = new Set<string>()
  const append = (session: Session, isChild: boolean) => {
    if (emitted.has(session.id)) return
    emitted.add(session.id)
    ordered.push({ session, child: isChild })
    for (const sub of [...(children.get(session.id) ?? [])].sort(compareGroups)) {
      append(sub, true)
    }
  }

  for (const root of [...roots].sort(compareGroups)) append(root, false)
  for (const session of [...sessions].sort(compareGroups)) append(session, false)
  return ordered
}

// The seeds and everything spawned under them.
function withDescendants(sessions: Session[], seeds: Session[]): Set<string> {
  const ids = new Set<string>()
  const pending = [...seeds]
  if (!pending.length) return ids
  const children = sessionChildren(sessions)
  for (const session of pending) {
    if (ids.has(session.id)) continue
    ids.add(session.id)
    for (const child of children.get(session.id) ?? []) pending.push(child)
  }
  return ids
}

// The seeds and every thread they were spawned under.
function withAncestors(sessions: Session[], seeds: Session[]): Set<string> {
  const byID = new Map(sessions.map((session) => [session.id, session]))
  const ids = new Set<string>()
  for (let session of seeds) {
    while (!ids.has(session.id)) {
      ids.add(session.id)
      session = byID.get(session.parent_id ?? '') ?? session
    }
  }
  return ids
}

// Threads that are running, unread or open stay listed, as do their parents.
// A turn waiting on a permission or question is still running.
function snoozedAway(sessions: Session[], now: Date, openId?: string): Set<string> {
  const busy = withAncestors(sessions, sessions.filter(
    (session) => session.status === 'running' || session.unread || session.id === openId,
  ))
  return withDescendants(sessions, sessions.filter((session) => isSnoozed(session, now) && !busy.has(session.id)))
}

// A family is finished as a whole: every member idle, read, unpinned and not
// open, and either its parent marked Done or every member Done or untouched.
function finishedFamilies(sessions: Session[], now: Date, openId?: string): Set<string> {
  const done = (session: Session) => session.user_mark === 'done'
  const stale = (session: Session) => now.getTime() - sessionTime(session, 'updated', now) >= UNTOUCHED_MS
  const safe = (session: Session) =>
    session.status === 'idle' && !session.unread && !session.pinned && session.id !== openId
  const ids = new Set(sessions.map((session) => session.id))
  const byID = new Map(sessions.map((session) => [session.id, session]))
  const finished = new Set<string>()
  for (const root of sessions) {
    if (root.parent_id && root.parent_id !== root.id && ids.has(root.parent_id)) continue
    const family = [...withDescendants(sessions, [root])].map((id) => byID.get(id)!)
    if (family.every(safe) && (done(root) || family.every((member) => done(member) || stale(member)))) {
      for (const member of family) finished.add(member.id)
    }
  }
  return finished
}

const DATE_BUCKETS = [
  { key: 'date:today', label: 'Today' },
  { key: 'date:yesterday', label: 'Yesterday' },
  { key: 'date:7d', label: 'Previous 7 days' },
  { key: 'date:30d', label: 'Previous 30 days' },
  { key: 'date:older', label: 'Older' },
] as const

const STATUS_BUCKETS = [
  { key: 'status:running', label: 'Running' },
  { key: 'status:unread', label: 'Unread' },
  { key: 'status:attention', label: 'Needs attention' },
  { key: 'status:idle', label: 'Idle' },
] as const

// The person's own marks, most urgent first; Done sinks to the bottom.
const MARK_BUCKETS = [
  { key: 'mark:blocked', label: 'Blocked' },
  { key: 'mark:review', label: 'Needs review' },
  { key: 'mark:in_progress', label: 'In progress' },
  { key: 'mark:on_hold', label: 'On hold' },
  { key: 'mark:none', label: 'Unmarked' },
  { key: 'mark:done', label: 'Done' },
] as const

function startOfDay(date: Date): number {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()
}

function dateBucketKey(ms: number, now: Date): string {
  const todayStart = startOfDay(now)
  const dayMs = 24 * 60 * 60 * 1000
  if (ms >= todayStart) return 'date:today'
  if (ms >= todayStart - dayMs) return 'date:yesterday'
  if (ms >= todayStart - 7 * dayMs) return 'date:7d'
  if (ms >= todayStart - 30 * dayMs) return 'date:30d'
  return 'date:older'
}

function statusBucketKey(session: Session): string {
  if (session.status === 'running') return 'status:running'
  if (session.unread) return 'status:unread'
  if (session.status === 'error' || session.status === 'interrupted') return 'status:attention'
  return 'status:idle'
}

function groupByBuckets(
  items: SessionListItem[],
  order: ReadonlyArray<{ key: string; label: string }>,
  bucketKeyOf: (item: SessionListItem) => string,
): SessionProjectGroup[] {
  const buckets = new Map<string, SessionProjectGroup>(
    order.map((entry) => [entry.key, { key: entry.key, label: entry.label, items: [] }]),
  )
  for (const item of items) {
    const bucket = buckets.get(bucketKeyOf(item))
    if (bucket) bucket.items.push(item)
  }
  return [...buckets.values()]
    .filter((bucket) => bucket.items.length > 0)
    .map((bucket) => ({ ...bucket, items: withLocalChildState(bucket.items) }))
}

export function sidebarSessionSections(sessions: Session[], options: SidebarFilterOptions = {}): SessionSections {
  const sortBy = options.sortBy ?? 'updated'
  const show = options.show ?? 'all'
  const groupBy = options.groupBy ?? 'project'
  const now = options.now ?? new Date()

  let visible: Session[]
  if (show === 'snoozed') {
    const snoozed = withDescendants(sessions, sessions.filter((session) => isSnoozed(session, now)))
    visible = sessions.filter((session) => snoozed.has(session.id))
  } else {
    const away = snoozedAway(sessions, now, options.openId)
    visible = sessions.filter((session) => !away.has(session.id) && (show === 'all' || matchesShowFilter(session, show)))
  }
  const finished = options.tuck && show === 'all' ? finishedFamilies(visible, now, options.openId) : new Set<string>()
  const finishedItems = groupSessionsForDisplay(visible.filter((session) => finished.has(session.id)), sortBy, now)
  visible = visible.filter((session) => !finished.has(session.id))
  const pinned = withDescendants(visible, visible.filter((session) => session.pinned))
  const pinnedItems = groupSessionsForDisplay(visible.filter((session) => pinned.has(session.id)), sortBy, now)
  const recentItems = groupSessionsForDisplay(visible.filter((session) => !pinned.has(session.id)), sortBy, now)
  const lists = { pinnedItems, recentItems, finishedItems }

  if (groupBy === 'none') {
    return { ...lists, groups: [], ungrouped: recentItems }
  }
  if (groupBy === 'date') {
    return {
      ...lists,
      groups: groupByBuckets(recentItems, DATE_BUCKETS, (item) => dateBucketKey(sessionTime(item.session, sortBy, now), now)),
      ungrouped: [],
    }
  }
  if (groupBy === 'status') {
    return {
      ...lists,
      groups: groupByBuckets(recentItems, STATUS_BUCKETS, (item) => statusBucketKey(item.session)),
      ungrouped: [],
    }
  }
  if (groupBy === 'mark') {
    return {
      ...lists,
      groups: groupByBuckets(recentItems, MARK_BUCKETS, (item) => `mark:${item.session.user_mark || 'none'}`),
      ungrouped: [],
    }
  }
  return { ...lists, ...sessionsByProject(recentItems, options.projects ?? [], show === 'all') }
}

export function applySessionDragOrder(
  groups: SessionProjectGroup[],
  order: SessionBlockKey[] | null,
): SessionProjectGroup[] {
  if (!order) return groups
  const rank = new Map(order.map((key, index) => [key, index]))
  return [...groups].sort(
    (a, b) =>
      (rank.get(sessionProjectBlockKey(a.key)) ?? order.length) -
      (rank.get(sessionProjectBlockKey(b.key)) ?? order.length),
  )
}

// The viewer's own order on this device, then the server's.
export function orderProjects(projects: Project[], order: string[]): Project[] {
  const rank = new Map(order.map((id, index) => [id, index]))
  return [...projects].sort((a, b) => (rank.get(a.id) ?? order.length) - (rank.get(b.id) ?? order.length))
}

export function sessionPage(items: SessionListItem[], limit: number) {
  return { items: items.slice(0, limit), total: items.length }
}

export function sessionDisplayBlocks(
  groups: SessionProjectGroup[],
  ungrouped: SessionListItem[],
  expandedProjects: Set<string>,
  showAllUngrouped: boolean,
  collapsedProjects: Set<string>,
): SessionDisplayBlock[] {
  const blocks: SessionDisplayBlock[] = groups.map((group) => ({
    kind: 'project',
    key: sessionProjectBlockKey(group.key),
    group,
    items: sessionPage(group.items, expandedProjects.has(group.key) ? group.items.length : PROJECT_SESSION_LIMIT).items,
    collapsed: collapsedProjects.has(group.key),
  }))
  if (!ungrouped.length) return blocks

  blocks.push({
    kind: 'ungrouped',
    key: UNGROUPED_BLOCK_KEY,
    ...sessionPage(ungrouped, showAllUngrouped ? ungrouped.length : PROJECT_SESSION_LIMIT),
  })
  return blocks
}
