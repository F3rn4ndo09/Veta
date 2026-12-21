// Priority, status and SLA badges of the help desk.
import { type Priority, PRIORITY_LABEL, type Status, STATUS_LABEL, type Ticket } from './api'

const base = 'inline-block rounded-full px-2.5 py-1 text-xs whitespace-nowrap'

const PRIORITY_TONE: Record<Priority, string> = {
  baja: 'bg-surface-2 text-sub',
  media: 'bg-brand-50 text-brand-700',
  alta: 'bg-brand-200 text-brand-800',
  critica: 'bg-danger/15 text-danger font-medium',
}

const STATUS_TONE: Record<Status, string> = {
  abierto: 'bg-brand-600 text-white',
  en_proceso: 'bg-brand-100 text-brand-800',
  en_espera: 'bg-surface-2 text-brand-ink',
  resuelto: 'bg-ok/15 text-ok',
  cerrado: 'bg-surface-2 text-sub',
  cancelado: 'bg-surface-2 text-sub line-through',
}

export function PriorityBadge({ priority }: { priority: Priority }) {
  return <span className={`${base} ${PRIORITY_TONE[priority]}`}>{PRIORITY_LABEL[priority]}</span>
}

export function StatusBadge({ status }: { status: Status }) {
  return <span className={`${base} ${STATUS_TONE[status]}`}>{STATUS_LABEL[status]}</span>
}

function left(ms: number): string {
  const m = Math.round(ms / 60000)
  if (m < 60) return `${m} min`
  const h = Math.floor(m / 60)
  if (h < 48) return `${h} h ${m % 60 ? `${m % 60} min` : ''}`.trim()
  return `${Math.floor(h / 24)} días`
}

/** Time left to the resolution deadline, «vencido» in red, or nothing once it no longer runs. */
export function SlaBadge({ ticket, now = Date.now() }: { ticket: Ticket; now?: number }) {
  if (ticket.overdue) return <span className={`${base} bg-danger text-white font-medium`}>Vencido</span>
  if (ticket.paused) return <span className={`${base} bg-surface-2 text-sub`}>En pausa</span>
  if (ticket.status !== 'abierto' && ticket.status !== 'en_proceso') return <span className="text-xs text-sub">—</span>
  const ms = new Date(ticket.resolution_due_at).getTime() - now
  if (ms <= 0) return <span className={`${base} bg-danger text-white font-medium`}>Vencido</span>
  return <span className={`${base} ${ms < 3600_000 ? 'bg-danger/15 text-danger' : 'bg-brand-50 text-brand-700'}`}>Quedan {left(ms)}</span>
}
