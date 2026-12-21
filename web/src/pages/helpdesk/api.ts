// Shapes of /api/v1/helpdesk (spec v0.4.0 §5.2).
export type Priority = 'baja' | 'media' | 'alta' | 'critica'
export type Status = 'abierto' | 'en_proceso' | 'en_espera' | 'resuelto' | 'cerrado' | 'cancelado'

export interface Person {
  id: string
  name: string
}

export interface Ticket {
  id: string
  code: string
  title: string
  description: string
  asset: string
  priority: Priority
  status: Status
  requester: Person
  assignee: Person | null
  category: Person
  sede: Person | null
  created_at: string
  updated_at: string
  first_response_at: string | null
  resolved_at: string | null
  closed_at: string | null
  canceled_at: string | null
  response_due_at: string
  resolution_due_at: string
  paused: boolean
  solution: string
  cancel_reason: string
  reopen_count: number
  overdue: boolean
}

export interface Entry {
  type: 'comment' | 'event'
  at: string
  author: Person | null
  body?: string
  internal?: boolean
  kind?: string
  from?: string
  to?: string
  note?: string
  attachments?: string[]
}

export interface Detail extends Ticket {
  attachments: string[]
  timeline: Entry[]
  can: { comment: boolean; internal: boolean; assign: boolean; edit: boolean; statuses: Status[] }
}

export interface Summary {
  open: number
  unassigned: number
  overdue: number
  mine: number
}

export interface Category {
  id: string
  name: string
  active: boolean
  sort: number
  owner_role_id: string | null
}

export interface Sla {
  priority: Priority
  response_minutes: number
  resolution_minutes: number
  always: boolean
}

export const PRIORITIES: Priority[] = ['baja', 'media', 'alta', 'critica']

export const PRIORITY_LABEL: Record<Priority, string> = { baja: 'Baja', media: 'Media', alta: 'Alta', critica: 'Crítica' }

export const STATUS_LABEL: Record<Status, string> = {
  abierto: 'Abierto', en_proceso: 'En proceso', en_espera: 'En espera', resuelto: 'Resuelto', cerrado: 'Cerrado', cancelado: 'Cancelado',
}

export const FINAL: Status[] = ['cerrado', 'cancelado']

export const MAX_ATTACHMENTS = 5

/** "30 min", "4 h", "72 h" for a number of minutes (the spec states SLAs in hours). */
export function duration(minutes: number): string {
  if (minutes < 60) return `${minutes} min`
  const h = minutes / 60
  return `${Number.isInteger(h) ? h : h.toFixed(1).replace('.', ',')} h`
}

/** Path of an attachment of a ticket. */
export function attachmentUrl(code: string, sha: string): string {
  return `/api/v1/helpdesk/tickets/${encodeURIComponent(code)}/attachments/${sha}`
}
