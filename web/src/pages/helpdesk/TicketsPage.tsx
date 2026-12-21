// /mesa-de-ayuda (spec v0.4.0 §5.2): «Mis tickets» for everyone and, for
// those who attend, the «Bandeja» with its four counters and filters.
import { Plus } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { api, errorMessage, type ListResponse, query } from '../../api'
import { useSession } from '../../auth/session'
import { Skeleton } from '../../components/Loaders'
import { Alert, Card, Checkbox, Empty, PageHeader, Pager, SelectField, TableWrap, TextField } from '../../components/ui'
import { type Category, type Person, PRIORITIES, PRIORITY_LABEL, STATUS_LABEL, type Status, type Summary, type Ticket } from './api'
import { PriorityBadge, SlaBadge, StatusBadge } from './badges'

const LIMIT = 25
const date = new Intl.DateTimeFormat('es-CO', { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })

function Tabs({ inbox }: { inbox: boolean }) {
  const tab = (to: string, label: string, current: boolean) => (
    <li>
      <Link
        to={to}
        aria-current={current ? 'page' : undefined}
        className={'inline-flex min-h-11 items-center px-3 text-sm whitespace-nowrap no-underline ' +
          (current ? 'border-b-2 border-brand font-medium text-brand-ink' : 'text-sub hover:text-brand-ink')}
      >
        {label}
      </Link>
    </li>
  )
  return (
    <nav aria-label="Mesa de ayuda" className="-mt-2 overflow-x-auto">
      <ul className="m-0 flex list-none gap-1 border-b border-line p-0">
        {tab('/mesa-de-ayuda', 'Mis tickets', !inbox)}
        {tab('/mesa-de-ayuda?vista=bandeja', 'Bandeja', inbox)}
      </ul>
    </nav>
  )
}

function SummaryStrip({ s }: { s: Summary }) {
  const items: [string, number][] = [['Abiertos', s.open], ['Sin asignar', s.unassigned], ['Vencidos', s.overdue], ['Míos', s.mine]]
  return (
    <ul aria-label="Resumen de la bandeja" className="m-0 grid list-none grid-cols-2 gap-4 p-0 lg:grid-cols-4">
      {items.map(([label, n]) => (
        <li key={label} className="glass-1 flex flex-col gap-1 rounded-2xl p-5">
          <span className="text-xs tracking-[0.12em] text-sub uppercase">{label}</span>
          <span className={'font-serif text-3xl ' + (label === 'Vencidos' && n > 0 ? 'text-danger' : 'text-title')}>{n}</span>
        </li>
      ))}
    </ul>
  )
}

export function TicketsPage() {
  const { me, can } = useSession()
  const ready = Boolean(me)
  const attender = can('servicio.mesa.atender')
  const [params, setParams] = useSearchParams()
  const inbox = attender && params.get('vista') === 'bandeja'
  const [status, setStatus] = useState('activos')
  const [priority, setPriority] = useState('')
  const [category, setCategory] = useState('')
  const [assignee, setAssignee] = useState('')
  const [overdue, setOverdue] = useState(false)
  const [q, setQ] = useState('')
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState<{ items: Ticket[]; total: number } | null>(null)
  const [summary, setSummary] = useState<Summary | null>(null)
  const [attenders, setAttenders] = useState<Person[]>([])
  const [categories, setCategories] = useState<Category[]>([])
  const [error, setError] = useState('')

  useEffect(() => {
    if (!ready || !inbox) return
    api.get<Summary>('/helpdesk/summary').then(setSummary).catch(() => setSummary(null))
    api.get<ListResponse<Person>>('/helpdesk/attenders').then((r) => setAttenders(r.items)).catch(() => setAttenders([]))
    api.get<ListResponse<Category>>('/helpdesk/categories').then((r) => setCategories(r.items)).catch(() => setCategories([]))
  }, [ready, inbox])

  useEffect(() => {
    if (!ready) return
    let live = true
    setError('')
    const qs = inbox
      ? query({ scope: 'all', status, priority, category, assignee, overdue: overdue || undefined, q: q.trim(), limit: LIMIT, offset })
      : query({ scope: 'mine', status, limit: LIMIT, offset })
    api.get<{ items: Ticket[]; total: number }>('/helpdesk/tickets' + qs)
      .then((r) => live && setData(r))
      .catch((e) => live && setError(errorMessage(e)))
    return () => {
      live = false
    }
  }, [ready, inbox, status, priority, category, assignee, overdue, q, offset])

  // A filter change goes back to the first page.
  const set = <T,>(fn: (v: T) => void) => (v: T) => {
    fn(v)
    setOffset(0)
  }

  useEffect(() => {
    if (ready && params.get('vista') === 'bandeja' && !attender) setParams({}, { replace: true })
  }, [ready, params, attender, setParams])

  return (
    <>
      <PageHeader eyebrow="Servicio" title="Mesa de ayuda" text="Reporte fallas de equipos, red, correo o sistemas y siga su atención.">
        <Link to="/mesa-de-ayuda/nuevo" className="press inline-flex min-h-11 items-center gap-2 rounded-md bg-brand-700 px-4 text-sm font-medium text-light no-underline hover:bg-brand-800 hover:text-light">
          <Plus aria-hidden="true" className="size-4" /> Nuevo ticket
        </Link>
      </PageHeader>
      {attender && <Tabs inbox={inbox} />}
      {inbox && summary && <SummaryStrip s={summary} />}
      {error && <Alert>{error}</Alert>}
      <Card>
        <div className="mb-4 flex flex-wrap items-end gap-3">
          <SelectField label="Estado" value={status} onChange={(e) => set(setStatus)(e.target.value)} className="w-44">
            <option value="activos">Activos</option>
            <option value="">Todos</option>
            {(Object.keys(STATUS_LABEL) as Status[]).map((s) => <option key={s} value={s}>{STATUS_LABEL[s]}</option>)}
          </SelectField>
          {inbox && (
            <>
              <SelectField label="Prioridad" value={priority} onChange={(e) => set(setPriority)(e.target.value)} className="w-36">
                <option value="">Todas</option>
                {PRIORITIES.map((p) => <option key={p} value={p}>{PRIORITY_LABEL[p]}</option>)}
              </SelectField>
              <SelectField label="Categoría" value={category} onChange={(e) => set(setCategory)(e.target.value)} className="w-52">
                <option value="">Todas</option>
                {categories.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
              </SelectField>
              <SelectField label="Asignado" value={assignee} onChange={(e) => set(setAssignee)(e.target.value)} className="w-44">
                <option value="">Todos</option>
                <option value="me">A mí</option>
                <option value="none">Sin asignar</option>
                {attenders.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
              </SelectField>
              <TextField label="Buscar" type="search" placeholder="Código o título" value={q} onChange={(e) => set(setQ)(e.target.value)} className="w-52" />
              <Checkbox label="Solo vencidos" checked={overdue} onChange={(e) => set(setOverdue)(e.target.checked)} className="min-h-11" />
            </>
          )}
        </div>
        {!data ? (
          <Skeleton rows={5} />
        ) : data.items.length === 0 ? (
          <Empty>{inbox ? 'No hay tickets con estos filtros.' : 'No tiene tickets. Use «Nuevo ticket» para reportar una falla.'}</Empty>
        ) : (
          <>
            <TableWrap>
              <table className="data-table min-w-[860px]">
                <thead>
                  <tr>
                    <th scope="col">Código</th>
                    <th scope="col">Título</th>
                    <th scope="col">Prioridad</th>
                    <th scope="col">Estado</th>
                    <th scope="col">ANS</th>
                    <th scope="col">{inbox ? 'Asignado' : 'Atiende'}</th>
                    {inbox && <th scope="col">Solicitante</th>}
                    <th scope="col">Creado</th>
                  </tr>
                </thead>
                <tbody>
                  {data.items.map((t) => (
                    <tr key={t.id}>
                      <th scope="row" className="font-medium whitespace-nowrap"><Link to={`/mesa-de-ayuda/${t.code}`}>{t.code}</Link></th>
                      <td>{t.title}</td>
                      <td><PriorityBadge priority={t.priority} /></td>
                      <td><StatusBadge status={t.status} /></td>
                      <td><SlaBadge ticket={t} /></td>
                      <td>{t.assignee?.name ?? <span className="text-sub">Sin asignar</span>}</td>
                      {inbox && <td>{t.requester.name}</td>}
                      <td className="whitespace-nowrap text-sub">{date.format(new Date(t.created_at))}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </TableWrap>
            <Pager offset={offset} limit={LIMIT} total={data.total} onChange={setOffset} />
          </>
        )}
      </Card>
    </>
  )
}
