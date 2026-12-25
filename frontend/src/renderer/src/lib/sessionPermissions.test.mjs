import { describe, expect, test } from 'bun:test'
import { activePermissionIDs, resolveInactivePermissions } from './sessionPermissions'
import { coalesceSessionEvents } from './sessionEvents'
import { buildTimeline } from '@/components/session/timeline'

const options = [
  { id: 'auto', name: 'Approve', kind: 'allow_once' },
  { id: 'plan', name: 'Keep planning', kind: 'reject_once' },
]
function request(seq, id, permission = {}) {
  return {
    seq, first_seq: seq, projection_key: `perm:${id}`, session_id: 'thread', type: 'permission_request',
    at: new Date(seq * 1000).toISOString(),
    permission: { id, status: 'pending', content: `plan ${id}`, options, ...permission },
  }
}
const response = (seq, id) => ({
  ...request(seq, id), projection_key: `perm:${id}:response`, type: 'permission_response',
  permission: { id, status: 'selected', options },
})
const sessionViewPipeline = (events, permissions = []) =>
  coalesceSessionEvents(resolveInactivePermissions(events, activePermissionIDs(events, permissions)))
const anchoredCards = (events) =>
  buildTimeline([], events, 'thread', false, []).anchored.filter((i) => i.kind === 'event' && i.event.type === 'permission_request')

describe('stale permission requests', () => {
  test('synthetic cancel survives coalescing', () => {
    const events = [request(1, 'p1')]
    const out = resolveInactivePermissions(events, new Set())
    expect(out[1].seq).toBeUndefined()
    expect(out[1].first_seq).toBeUndefined()
    expect(out[1].projection_key).toBeUndefined()
    expect(coalesceSessionEvents(out).some((e) => e.type === 'permission_response' && e.permission.status === 'cancelled')).toBe(true)
  })

  test('older unanswered plan does not anchor once a newer plan is answered', () => {
    const events = [request(1, 'p1'), request(2, 'p2'), response(3, 'p2')]
    expect(anchoredCards(sessionViewPipeline(events))).toHaveLength(0)
  })

  test('older plan is superseded even while in the active set', () => {
    const events = [request(1, 'p1'), request(2, 'p2')]
    const out = sessionViewPipeline(events)
    const cards = anchoredCards(out)
    expect(cards.map((c) => c.event.permission.id)).toEqual(['p2'])
  })

  // Questions are never anchored by buildTimeline (isPendingCard skips them); they stay inline and must not be cancelled.
  test('unanswered question outside the active set is left alone', () => {
    const q = request(1, 'q1', { content: undefined, options: undefined, questions: [{ id: 'a', question: 'Which?' }] })
    const out = coalesceSessionEvents(resolveInactivePermissions([q], new Set()))
    expect(out.map((e) => e.type)).toEqual(['permission_request'])
  })

  test('live sole plan request still anchors', () => {
    const events = [request(1, 'p1')]
    expect(anchoredCards(sessionViewPipeline(events))).toHaveLength(1)
  })
})
