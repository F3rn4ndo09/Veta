// /mesa-de-ayuda/:code (spec v0.4.0 §5.2): description and conversation
// (comments and events in time order, internal notes set apart), the side
// panel with the ticket's data and deadlines, and the actions the server
// says the viewer may take now (detail.can).
import { ArrowLeft, Lock } from 'lucide-react'
import { type FormEvent, type ReactNode, useCallback, useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { api, ApiError, errorMessage, type ListResponse } from '../../api'
import { Skeleton } from '../../components/Loaders'
import { Alert, Button, Card, Checkbox, PageHeader, SelectField } from '../../components/ui'
import {
  attachmentUrl, type Category, type Detail, type Entry, FINAL, type Person, type Priority, PRIORITIES, PRIORITY_LABEL,
  type Status, STATUS_LABEL,
} from './api'
import { AttachmentPicker, type Uploaded } from './Attachments'
import { PriorityBadge, SlaBadge, StatusBadge } from './badges'

const when = new Intl.DateTimeFormat('es-CO', { day: 'numeric', month: 'short', year: 'numeric', hour: 'numeric', minute: '2-digit' })
const fmt = (iso: string | null) => (iso ? when.format(new Date(iso)) : '—')

/** Label of the button that moves the ticket from `from` to `to`. */
function actionLabel(from: Status, to: Status): string {
  switch (to) {
    case 'en_proceso':
      return from === 'resuelto' ? 'Reabrir' : from === 'en_espera' ? 'Reanudar' : 'Iniciar atención'
    case 'en_espera':
      return 'Poner en espera'
    case 'resuelto':
      return 'Marcar resuelto'
    case 'cerrado':
      return 'Confirmar solución y cerrar'
    case 'cancelado':
      return 'Cancelar ticket'
    default:
      return STATUS_LABEL[to]
  }
}

function eventText(e: Entry): string {
  const label = (s?: string) => (s && s in STATUS_LABEL ? STATUS_LABEL[s as Status] : s || '—')
  switch (e.kind) {
    case 'created':
      return 'creó el ticket'
    case 'assigned':
      return e.to ? `asignó el ticket a ${e.to}` : 'quitó la asignación'
    case 'status':
      return `cambió el estado de ${label(e.from)} a ${label(e.to)}`
    case 'reopened':
      return 'reabrió el ticket'
    case 'priority':
      return `cambió la prioridad de ${PRIORITY_LABEL[e.from as Priority] ?? e.from} a ${PRIORITY_LABEL[e.to as Priority] ?? e.to}`
    case 'category':
      return `cambió la categoría de ${e.from} a ${e.to}`
    case 'overdue':
      return 'El ticket quedó vencido'
    default:
      return e.kind ?? ''
  }
}

function Images({ code, shas }: { code: string; shas: string[] }) {
  if (shas.length === 0) return null
  return (
    <ul className="m-0 flex list-none flex-wrap gap-2 p-0">
      {shas.map((sha) => (
        <li key={sha}>
          <a href={attachmentUrl(code, sha)} target="_blank" rel="noreferrer" className="block overflow-hidden rounded-lg border border-line">
            <img src={attachmentUrl(code, sha)} alt="Captura adjunta" className="h-24 w-32 object-cover" loading="lazy" />
          </a>
        </li>
      ))}
    </ul>
  )
}

function Timeline({ d }: { d: Detail }) {
  return (
    <ol className="m-0 flex list-none flex-col gap-3 p-0">
      {d.timeline.map((e, i) =>
        e.type === 'comment' ? (
          <li key={i} className={'rounded-xl border p-4 ' + (e.internal ? 'border-brand-300 border-dashed bg-brand-50/60' : 'border-line bg-surface/60')}>
            <p className="m-0 flex flex-wrap items-center gap-2 text-xs text-sub">
              <span className="font-medium text-ink">{e.author?.name ?? 'Sistema'}</span>
              <span>{fmt(e.at)}</span>
              {e.internal && (
                <span className="inline-flex items-center gap-1 rounded-full bg-brand-100 px-2 py-0.5 text-brand-800">
                  <Lock aria-hidden="true" className="size-3" />Interna
                </span>
              )}
            </p>
            <p className="mt-2 mb-0 text-sm whitespace-pre-wrap text-ink">{e.body}</p>
            {e.attachments && e.attachments.length > 0 && <div className="mt-3"><Images code={d.code} shas={e.attachments} /></div>}
          </li>
        ) : (
          <li key={i} className="flex flex-wrap gap-x-2 px-1 text-xs text-sub">
            <span>{e.kind === 'overdue' ? eventText(e) : <><span className="text-ink">{e.author?.name ?? 'El sistema'}</span> {eventText(e)}</>}</span>
            {e.note && e.kind !== 'status' && <span>· {e.note}</span>}
            {e.note && e.kind === 'status' && e.to === 'cancelado' && <span>· Motivo: {e.note}</span>}
            <span>· {fmt(e.at)}</span>
          </li>
        ),
      )}
    </ol>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <dt className="text-xs text-sub">{label}</dt>
      <dd className="m-0 text-sm text-ink">{children}</dd>
    </div>
  )
}

export function TicketPage() {
  const { code = '' } = useParams()
  const [d, setD] = useState<Detail | null>(null)
  const [loadError, setLoadError] = useState('')
  const [error, setError] = useState('')
  const [attenders, setAttenders] = useState<Person[]>([])
  const [categories, setCategories] = useState<Category[]>([])
  // Comment box.
  const [body, setBody] = useState('')
  const [internal, setInternal] = useState(false)
  const [files, setFiles] = useState<Uploaded[]>([])
  const [sending, setSending] = useState(false)
  // Status change being confirmed.
  const [pending, setPending] = useState<Status | null>(null)
  const [text, setText] = useState('')
  const [textError, setTextError] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      setD(await api.get<Detail>(`/helpdesk/tickets/${encodeURIComponent(code)}`))
    } catch (e) {
      setLoadError(e instanceof ApiError && e.status === 404 ? 'El ticket no existe o no tiene acceso a él.' : errorMessage(e))
    }
  }, [code])

  useEffect(() => {
    void load()
  }, [load])

  const canAssign = d?.can.assign ?? false
  const canEdit = d?.can.edit ?? false
  useEffect(() => {
    if (canAssign) api.get<ListResponse<Person>>('/helpdesk/attenders').then((r) => setAttenders(r.items)).catch(() => setAttenders([]))
    if (canEdit) api.get<ListResponse<Category>>('/helpdesk/categories').then((r) => setCategories(r.items)).catch(() => setCategories([]))
  }, [canAssign, canEdit])

  async function act(fn: () => Promise<Detail>) {
    setError('')
    try {
      setD(await fn())
      return true
    } catch (e) {
      setError(errorMessage(e))
      return false
    }
  }

  const path = `/helpdesk/tickets/${encodeURIComponent(code)}`

  async function comment(e: FormEvent) {
    e.preventDefault()
    if (!body.trim()) return setError('Escriba el comentario.')
    setSending(true)
    const ok = await act(() => api.post<Detail>(path + '/comments', { body: body.trim(), internal, attachments: files.map((f) => f.sha256) }))
    setSending(false)
    if (ok) {
      setBody('')
      setInternal(false)
      setFiles([])
    }
  }

  async function confirm(e: FormEvent) {
    e.preventDefault()
    if (!pending) return
    setTextError('')
    if (pending === 'resuelto' && !text.trim()) return setTextError('Describa la solución.')
    if (pending === 'cancelado' && !text.trim()) return setTextError('Escriba el motivo.')
    setBusy(true)
    const ok = await act(() => api.post<Detail>(path + '/status', {
      status: pending, solution: pending === 'resuelto' ? text.trim() : '', reason: pending === 'cancelado' ? text.trim() : '',
    }))
    setBusy(false)
    if (ok) {
      setPending(null)
      setText('')
    }
  }

  function start(to: Status) {
    setTextError('')
    setText('')
    if (to === 'resuelto' || to === 'cancelado') {
      setPending(to)
      return
    }
    void act(() => api.post<Detail>(path + '/status', { status: to, solution: '', reason: '' }))
  }

  if (loadError) {
    return (
      <>
        <PageHeader eyebrow="Mesa de ayuda" title={code} />
        <Alert>{loadError}</Alert>
        <Link to="/mesa-de-ayuda">Volver a la mesa de ayuda</Link>
      </>
    )
  }
  if (!d) return <Card><Skeleton rows={8} /></Card>

  return (
    <>
      <Link to="/mesa-de-ayuda" className="-mb-3 inline-flex w-fit items-center gap-1.5 text-sm no-underline">
        <ArrowLeft aria-hidden="true" className="size-4" /> Mesa de ayuda
      </Link>
      <PageHeader eyebrow={d.code} title={d.title}>
        <StatusBadge status={d.status} />
        <PriorityBadge priority={d.priority} />
        <SlaBadge ticket={d} />
      </PageHeader>
      {error && <Alert>{error}</Alert>}
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <div className="flex min-w-0 flex-col gap-6">
          <Card title="Descripción">
            <p className="m-0 text-sm whitespace-pre-wrap text-ink">{d.description}</p>
            {d.attachments.length > 0 && <div className="mt-4"><Images code={d.code} shas={d.attachments} /></div>}
            {d.solution && (
              <div className="mt-5 rounded-xl border border-ok/40 bg-ok/10 p-4">
                <h3 className="m-0 text-xs font-medium tracking-[0.12em] text-ok uppercase">Solución</h3>
                <p className="mt-1 mb-0 text-sm whitespace-pre-wrap text-ink">{d.solution}</p>
              </div>
            )}
            {d.cancel_reason && <p className="mt-4 mb-0 text-sm text-sub">Cancelado: {d.cancel_reason}</p>}
          </Card>
          <Card title="Conversación">
            <Timeline d={d} />
            {d.can.comment && (
              <form onSubmit={comment} className="mt-6 flex flex-col gap-3 border-t border-line pt-5">
                <label className="flex flex-col gap-1.5 text-sm text-ink">
                  Comentario
                  <textarea
                    value={body}
                    maxLength={5000}
                    rows={4}
                    onChange={(e) => setBody(e.target.value)}
                    className={'rounded-md border px-3 py-2 text-sm text-ink focus:border-brand ' + (internal ? 'border-brand-300 border-dashed bg-brand-50/60' : 'border-field bg-surface/70')}
                    placeholder={internal ? 'Solo lo verán quienes atienden la mesa.' : 'Escriba su mensaje.'}
                  />
                </label>
                {d.can.internal && <Checkbox label="Nota interna (solo quienes atienden)" checked={internal} onChange={(e) => setInternal(e.target.checked)} />}
                <AttachmentPicker value={files} onChange={setFiles} />
                <div><Button type="submit" variant="primary" busy={sending}>{internal ? 'Guardar nota interna' : 'Enviar comentario'}</Button></div>
              </form>
            )}
          </Card>
        </div>

        <div className="flex flex-col gap-6 lg:sticky lg:top-24">
          {d.can.statuses.length > 0 && (
            <Card title="Acciones">
              {pending ? (
                <form onSubmit={confirm} className="flex flex-col gap-3">
                  <label className="flex flex-col gap-1.5 text-sm text-ink">
                    {pending === 'resuelto' ? 'Solución' : 'Motivo de la cancelación'}
                    <textarea
                      value={text}
                      rows={4}
                      maxLength={5000}
                      onChange={(e) => setText(e.target.value)}
                      aria-invalid={Boolean(textError)}
                      aria-describedby={textError ? 'estado-error' : undefined}
                      className="rounded-md border border-field bg-surface/70 px-3 py-2 text-sm text-ink focus:border-brand"
                    />
                  </label>
                  {textError && <p id="estado-error" role="alert" className="m-0 text-xs text-danger">{textError}</p>}
                  <div className="flex flex-wrap gap-2">
                    <Button type="submit" variant="primary" busy={busy}>Confirmar</Button>
                    <Button type="button" onClick={() => setPending(null)}>Volver</Button>
                  </div>
                </form>
              ) : (
                <div className="flex flex-col gap-2">
                  {d.can.statuses.map((s) => (
                    <Button key={s} variant={s === 'cancelado' ? 'secondary' : 'primary'} onClick={() => start(s)}>{actionLabel(d.status, s)}</Button>
                  ))}
                  {d.status === 'resuelto' && <p className="m-0 text-xs text-sub">Si no responde, el ticket se cierra solo a los 7 días.</p>}
                </div>
              )}
            </Card>
          )}
          <Card title="Detalles">
            <dl className="m-0 flex flex-col gap-3">
              <Field label="Estado"><StatusBadge status={d.status} />{d.paused && <span className="ml-2 text-xs text-sub">ANS en pausa</span>}</Field>
              <Field label="Prioridad">
                {d.can.edit && !FINAL.includes(d.status) ? (
                  <SelectField label="Prioridad" className="[&>label]:sr-only" value={d.priority} onChange={(e) => act(() => api.patch<Detail>(path, { priority: e.target.value }))}>
                    {PRIORITIES.map((p) => <option key={p} value={p}>{PRIORITY_LABEL[p]}</option>)}
                  </SelectField>
                ) : <PriorityBadge priority={d.priority} />}
              </Field>
              <Field label="Categoría">
                {d.can.edit && categories.length > 0 && !FINAL.includes(d.status) ? (
                  <SelectField label="Categoría" className="[&>label]:sr-only" value={d.category.id} onChange={(e) => act(() => api.patch<Detail>(path, { category_id: e.target.value }))}>
                    {categories.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
                  </SelectField>
                ) : d.category.name}
              </Field>
              <Field label="Asignado">
                {d.can.assign && !FINAL.includes(d.status) ? (
                  <SelectField
                    label="Asignado"
                    className="[&>label]:sr-only"
                    value={d.assignee?.id ?? ''}
                    onChange={(e) => act(() => api.post<Detail>(path + '/assign', { assignee_id: e.target.value || null }))}
                  >
                    <option value="">Sin asignar</option>
                    {attenders.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
                  </SelectField>
                ) : d.assignee?.name ?? <span className="text-sub">Sin asignar</span>}
              </Field>
              <Field label="Solicitante">{d.requester.name}</Field>
              <Field label="Sede">{d.sede?.name ?? '—'}</Field>
              <Field label="Equipo afectado">{d.asset || '—'}</Field>
              <Field label="Creado">{fmt(d.created_at)}</Field>
              <Field label="Primera respuesta">{d.first_response_at ? fmt(d.first_response_at) : <>Vence {fmt(d.response_due_at)}</>}</Field>
              <Field label="Solución">{d.resolved_at ? fmt(d.resolved_at) : <>Vence {fmt(d.resolution_due_at)}</>}</Field>
              {d.reopen_count > 0 && <Field label="Reabierto">{d.reopen_count === 1 ? '1 vez' : `${d.reopen_count} veces`}</Field>}
            </dl>
          </Card>
        </div>
      </div>
    </>
  )
}
