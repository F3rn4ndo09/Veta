import { Fragment, useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, errorMessage, query, type ListResponse } from '../api'
import { useSession } from '../auth/session'
import { Alert, Button, Card, Empty, PageHeader, Pager, SelectField, TableWrap, TextField } from '../components/ui'
import { actorLabel } from './auditActor'
import { Skeleton } from '../components/Loaders'

interface AuditEvent {
  id: number
  at: string
  user_id: string | null
  ip: string
  user_agent: string
  request_id: string
  action: string
  entity: string
  entity_id: string
  before: unknown
  after: unknown
}

const ENTITIES: [string, string][] = [['', 'Todas'], ['user', 'Usuarios'], ['role', 'Roles'], ['sede', 'Sedes'], ['tercero', 'Terceros']]

const ACTIONS: Record<string, string> = {
  'auth.login': 'Inicio de sesión',
  'auth.login_failed': 'Inicio de sesión fallido',
  'auth.logout': 'Cierre de sesión',
  'auth.locked': 'Cuenta bloqueada',
  'auth.mfa_enroll_started': '2FA: activación iniciada',
  'auth.mfa_enroll_failed': '2FA: código de activación erróneo',
  'auth.mfa_enrolled': '2FA activada',
  'auth.mfa_verified': '2FA verificada',
  'auth.mfa_verify_failed': '2FA: código erróneo',
  'auth.mfa_recovery_used': '2FA: código de recuperación usado',
  'auth.mfa_disabled': '2FA restablecida',
  'auth.password_changed': 'Contraseña cambiada',
  'auth.password_change_failed': 'Cambio de contraseña fallido',
  'auth.rate_limited': 'Demasiados intentos desde una IP',
  'user.password_reset': 'Contraseña restablecida',
  'user.create': 'Usuario creado',
  'user.update': 'Usuario modificado',
  'user.set_active': 'Usuario activado/desactivado',
  'user.set_roles': 'Roles de usuario cambiados',
  'role.set_permissions': 'Permisos de rol cambiados',
  'sede.create': 'Sede creada',
  'sede.update': 'Sede modificada',
  'tercero.create': 'Tercero creado',
  'tercero.update': 'Tercero modificado',
  'tercero.export': 'Terceros exportados',
}

const PAGE = 50
const fmt = new Intl.DateTimeFormat('es-CO', { dateStyle: 'medium', timeStyle: 'medium' })

/** yyyy-mm-dd (local) to RFC 3339 at the start or end of that day. */
function dayBound(day: string, end: boolean): string | undefined {
  if (!day) return undefined
  const d = new Date(day + (end ? 'T23:59:59.999' : 'T00:00:00'))
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString()
}

function Json({ label, value }: { label: string; value: unknown }) {
  if (value === null || value === undefined) return null
  return (
    <div className="flex min-w-0 flex-1 flex-col gap-1">
      <span className="text-xs text-sub">{label}</span>
      <pre className="m-0 max-h-72 overflow-auto rounded-md bg-surface-2 p-3 text-xs text-ink">{JSON.stringify(value, null, 2)}</pre>
    </div>
  )
}

export function AuditPage() {
  const { can } = useSession()
  const [filters, setFilters] = useState({ entity: '', entity_id: '', from: '', to: '' })
  const [applied, setApplied] = useState(filters)
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState<{ items: AuditEvent[]; total: number } | null>(null)
  const [names, setNames] = useState<Record<string, string>>({})
  const [open, setOpen] = useState<number | null>(null)
  const [error, setError] = useState('')

  const load = useCallback(() => {
    setError('')
    api.get<ListResponse<AuditEvent>>('/audit' + query({
      entity: applied.entity, entity_id: applied.entity_id.trim(),
      from: dayBound(applied.from, false), to: dayBound(applied.to, true), limit: PAGE, offset,
    }))
      .then((r) => setData({ items: r.items, total: r.total ?? r.items.length }))
      .catch((e) => setError(errorMessage(e)))
  }, [applied, offset])
  useEffect(load, [load])

  useEffect(() => {
    if (!can('sistema.usuarios.ver')) return
    api.get<ListResponse<{ id: string; full_name: string }>>('/users?limit=200')
      .then((r) => setNames(Object.fromEntries(r.items.map((u) => [u.id, u.full_name]))))
      .catch(() => {})
  }, [can])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setOffset(0)
    setApplied(filters)
  }

  return (
    <>
      <PageHeader eyebrow="Gestión TIC" title="Bitácora" />
      {error && <Alert>{error}</Alert>}
      <Card>
        <form onSubmit={submit} className="grid grid-cols-1 items-end gap-4 sm:grid-cols-2 lg:grid-cols-[1fr_1.4fr_1fr_1fr_auto]">
          <SelectField label="Entidad" value={filters.entity} onChange={(e) => setFilters({ ...filters, entity: e.target.value })}>
            {ENTITIES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
          </SelectField>
          <TextField label="Identificador de la entidad" value={filters.entity_id} onChange={(e) => setFilters({ ...filters, entity_id: e.target.value })} />
          <TextField label="Desde" type="date" value={filters.from} onChange={(e) => setFilters({ ...filters, from: e.target.value })} />
          <TextField label="Hasta" type="date" value={filters.to} onChange={(e) => setFilters({ ...filters, to: e.target.value })} />
          <Button type="submit">Filtrar</Button>
        </form>
        {data === null ? <Skeleton /> : data.items.length === 0 ? <Empty>No hay eventos para estos filtros.</Empty> : (
          <>
            <TableWrap>
              <table className="data-table min-w-[860px]">
                <thead>
                  <tr>
                    <th scope="col">Fecha y hora</th>
                    <th scope="col">Usuario</th>
                    <th scope="col">Acción</th>
                    <th scope="col">Entidad</th>
                    <th scope="col">IP</th>
                    <th scope="col"><span className="sr-only">Detalle</span></th>
                  </tr>
                </thead>
                <tbody>
                  {data.items.map((ev) => (
                    <Fragment key={ev.id}>
                      <tr>
                        <td className="whitespace-nowrap">{fmt.format(new Date(ev.at))}</td>
                        <td>{actorLabel(ev, names)}</td>
                        <th scope="row" className="font-medium">
                          {ACTIONS[ev.action] ?? ev.action}
                          <span className="block text-xs font-normal text-sub">{ev.action}</span>
                        </th>
                        <td>{ev.entity} <span className="block text-xs break-all text-sub">{ev.entity_id}</span></td>
                        <td>{ev.ip || '—'}</td>
                        <td className="text-right">
                          <Button aria-expanded={open === ev.id} onClick={() => setOpen(open === ev.id ? null : ev.id)}>
                            {open === ev.id ? 'Ocultar' : 'Detalle'}
                          </Button>
                        </td>
                      </tr>
                      {open === ev.id && (
                        <tr>
                          <td colSpan={6}>
                            <div className="flex flex-col gap-3 md:flex-row">
                              <Json label="Antes" value={ev.before} />
                              <Json label="Después" value={ev.after} />
                            </div>
                            <p className="m-0 mt-2 text-xs break-all text-sub">Solicitud {ev.request_id || '—'} · {ev.user_agent || 'sin agente'}</p>
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  ))}
                </tbody>
              </table>
            </TableWrap>
            <Pager offset={offset} limit={PAGE} total={data.total} onChange={setOffset} />
          </>
        )}
      </Card>
    </>
  )
}
