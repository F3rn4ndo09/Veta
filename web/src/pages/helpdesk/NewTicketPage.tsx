// /mesa-de-ayuda/nuevo (spec v0.4.0 §5.2): category, priority with its SLA
// spelled out, sede preselected from the header's sede picker, affected
// equipment, title, description and screenshots.
import { type FormEvent, useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { api, ApiError, errorMessage, type ListResponse } from '../../api'
import { useSession } from '../../auth/session'
import { Skeleton } from '../../components/Loaders'
import { Alert, Button, Card, fieldError, PageHeader, SelectField, TextField } from '../../components/ui'
import { type Category, duration, type Priority, PRIORITIES, PRIORITY_LABEL, type Sla, type Ticket } from './api'
import { AttachmentPicker, type Uploaded } from './Attachments'

interface SedeLite {
  id: string
  name: string
}

export function slaText(s: Sla | undefined): string {
  if (!s) return ''
  return `Respuesta en ${duration(s.response_minutes)} y solución en ${duration(s.resolution_minutes)}, ${s.always ? 'las 24 horas, todos los días' : 'en horario laboral'}.`
}

export function NewTicketPage() {
  const navigate = useNavigate()
  const { me, can } = useSession()
  const [categories, setCategories] = useState<Category[] | null>(null)
  const [slas, setSlas] = useState<Sla[]>([])
  const [sedes, setSedes] = useState<SedeLite[]>([])
  const [categoryId, setCategoryId] = useState('')
  const [priority, setPriority] = useState<Priority>('media')
  const [sedeId, setSedeId] = useState(() => localStorage.getItem('veta.sede') ?? '')
  const [asset, setAsset] = useState('')
  const [title, setTitle] = useState('')
  const [description, setDescription] = useState('')
  const [files, setFiles] = useState<Uploaded[]>([])
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<{ code: string; message: string } | null>(null)

  useEffect(() => {
    api.get<ListResponse<Category>>('/helpdesk/categories').then((r) => setCategories(r.items)).catch((e) => {
      setCategories([])
      setErr({ code: 'load', message: errorMessage(e) })
    })
    api.get<ListResponse<Sla>>('/helpdesk/sla').then((r) => setSlas(r.items)).catch(() => setSlas([]))
  }, [])

  useEffect(() => {
    if (!me || !can('core.sedes.ver')) return
    api.get<ListResponse<SedeLite>>('/sedes').then((r) => setSedes(r.items)).catch(() => setSedes([]))
  }, [me, can])

  const allowedSedes = me ? (me.all_sedes ? sedes : sedes.filter((s) => me.sedes.includes(s.id))) : []

  async function submit(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    if (!categoryId) return setErr({ code: 'category_id', message: 'Elija una categoría.' })
    if (!title.trim()) return setErr({ code: 'title', message: 'Escriba un título.' })
    if (!description.trim()) return setErr({ code: 'description', message: 'Describa la falla.' })
    setBusy(true)
    try {
      const sede = sedeId && (allowedSedes.some((s) => s.id === sedeId) || me?.sedes.includes(sedeId)) ? sedeId : null
      const t = await api.post<Ticket>('/helpdesk/tickets', {
        category_id: categoryId, priority, sede_id: sede, asset: asset.trim(), title: title.trim(), description: description.trim(),
        attachments: files.map((f) => f.sha256),
      })
      navigate(`/mesa-de-ayuda/${t.code}`)
    } catch (e) {
      setErr(e instanceof ApiError ? { code: e.code, message: e.message } : { code: 'unknown', message: errorMessage(e) })
      setBusy(false)
    }
  }

  const known = ['category_id', 'priority', 'sede_id', 'asset', 'title', 'description', 'attachments']

  return (
    <>
      <PageHeader eyebrow="Mesa de ayuda" title="Nuevo ticket" text="Cuéntenos qué falla. Quien atiende la mesa le responderá por aquí y le llegará un aviso." />
      <Card className="max-w-3xl">
        {categories === null ? (
          <Skeleton rows={6} />
        ) : (
          <form onSubmit={submit} noValidate className="flex flex-col gap-5">
            {err && !known.includes(err.code) && <Alert>{err.message}</Alert>}
            <div className="grid gap-5 sm:grid-cols-2">
              <SelectField label="Categoría" value={categoryId} onChange={(e) => setCategoryId(e.target.value)} error={fieldError(err, 'category_id')} required>
                <option value="">Elija una…</option>
                {categories.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
              </SelectField>
              <SelectField
                label="Prioridad"
                value={priority}
                onChange={(e) => setPriority(e.target.value as Priority)}
                error={fieldError(err, 'priority')}
                hint={slaText(slas.find((s) => s.priority === priority))}
              >
                {PRIORITIES.map((p) => <option key={p} value={p}>{PRIORITY_LABEL[p]}</option>)}
              </SelectField>
              {allowedSedes.length > 0 && (
                <SelectField label="Sede" value={sedeId} onChange={(e) => setSedeId(e.target.value)} error={fieldError(err, 'sede_id')}>
                  <option value="">Sin sede</option>
                  {allowedSedes.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
                </SelectField>
              )}
              <TextField label="Equipo afectado" hint="Opcional: nombre, placa o serial." value={asset} maxLength={150} onChange={(e) => setAsset(e.target.value)} error={fieldError(err, 'asset')} />
            </div>
            <TextField label="Título" value={title} maxLength={150} onChange={(e) => setTitle(e.target.value)} error={fieldError(err, 'title')} required />
            <label className="flex flex-col gap-1.5 text-sm text-ink">
              Descripción
              <textarea
                value={description}
                maxLength={5000}
                rows={6}
                onChange={(e) => setDescription(e.target.value)}
                aria-invalid={Boolean(fieldError(err, 'description'))}
                aria-describedby={fieldError(err, 'description') ? 'descripcion-error' : undefined}
                className="rounded-md border border-field bg-surface/70 px-3 py-2 text-sm text-ink focus:border-brand"
                placeholder="Qué pasa, desde cuándo y qué intentó."
              />
            </label>
            {fieldError(err, 'description') && <p id="descripcion-error" className="m-0 -mt-3 text-xs text-danger">{fieldError(err, 'description')}</p>}
            <AttachmentPicker value={files} onChange={setFiles} />
            {fieldError(err, 'attachments') && <p className="m-0 text-xs text-danger">{fieldError(err, 'attachments')}</p>}
            <div className="flex flex-wrap gap-3">
              <Button type="submit" variant="primary" busy={busy}>Crear ticket</Button>
              <Link to="/mesa-de-ayuda" className="inline-flex min-h-11 items-center px-3 text-sm">Cancelar</Link>
            </div>
          </form>
        )}
      </Card>
    </>
  )
}
