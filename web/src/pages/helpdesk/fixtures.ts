import type { Detail, Ticket } from './api'

export const ticket = (over: Partial<Ticket> = {}): Ticket => ({
  id: 't1', code: 'TIC-2026-0001', title: 'No imprime', description: 'La impresora de caja no responde', asset: 'HP-01',
  priority: 'media', status: 'abierto', requester: { id: 'u1', name: 'Ana' }, assignee: null,
  category: { id: 'c1', name: 'Impresoras y escáneres' }, sede: null,
  created_at: '2026-12-21T10:00:00Z', updated_at: '2026-12-21T10:00:00Z',
  first_response_at: null, resolved_at: null, closed_at: null, canceled_at: null,
  response_due_at: '2099-01-01T00:00:00Z', resolution_due_at: '2099-01-02T00:00:00Z',
  paused: false, solution: '', cancel_reason: '', reopen_count: 0, overdue: false, ...over,
})

export const detail = (over: Partial<Detail> = {}): Detail => ({
  ...ticket(),
  attachments: [],
  timeline: [{ type: 'event', at: '2026-12-21T10:00:00Z', author: { id: 'u1', name: 'Ana' }, kind: 'created' }],
  can: { comment: true, internal: false, assign: false, edit: false, statuses: ['cancelado'] },
  ...over,
})
