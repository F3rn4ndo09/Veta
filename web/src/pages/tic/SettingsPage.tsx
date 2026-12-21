// Gestión TIC › Configuración (spec v0.4.0 §7): company data and working
// schedule (sistema.configuracion.editar), and the help desk's categories
// and SLAs (servicio.mesa.configurar). Each tab shows with its permission.
import { type FormEvent, useEffect, useState } from 'react'
import { api, ApiError, errorMessage, type ListResponse } from '../../api'
import { useSession } from '../../auth/session'
import { Skeleton } from '../../components/Loaders'
import { Alert, Button, Card, Checkbox, fieldError, PageHeader, TableWrap, TextField } from '../../components/ui'
import { type Category, type Priority, PRIORITY_LABEL, type Sla } from '../helpdesk/api'
import { TicTabs } from '../SystemTabs'

interface Company {
  razon_social: string
  nit: string
  dv: string
  telefono: string
  correo: string
}

interface DaySpan {
  dia: number
  inicio: string
  fin: string
}

interface Schedule {
  zona: string
  dias: DaySpan[]
}

const DAYS = ['Lunes', 'Martes', 'Miércoles', 'Jueves', 'Viernes', 'Sábado', 'Domingo']
const DAYS_LOWER = ['lunes', 'martes', 'miércoles', 'jueves', 'viernes', 'sábado', 'domingo']

type ApiErr = { code: string; message: string } | null
const toErr = (e: unknown): ApiErr => (e instanceof ApiError ? { code: e.code, message: e.message } : { code: 'unknown', message: errorMessage(e) })

function CompanyForm({ initial }: { initial: Company }) {
  const [c, setC] = useState(initial)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiErr>(null)
  const [notice, setNotice] = useState('')
  const set = (k: keyof Company) => (e: { target: { value: string } }) => setC({ ...c, [k]: e.target.value })

  async function submit(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    setNotice('')
    setBusy(true)
    try {
      setC(await api.put<Company>('/settings/empresa', c))
      setNotice('Datos de la empresa guardados.')
    } catch (e) {
      setErr(toErr(e))
    } finally {
      setBusy(false)
    }
  }

  const known = ['razon_social', 'nit', 'dv', 'telefono', 'correo']
  return (
    <form onSubmit={submit} noValidate className="flex max-w-2xl flex-col gap-4">
      {err && !known.includes(err.code) && <Alert>{err.message}</Alert>}
      {notice && <Alert tone="success">{notice}</Alert>}
      <TextField label="Razón social" value={c.razon_social} maxLength={200} onChange={set('razon_social')} error={fieldError(err, 'razon_social')} />
      <div className="grid gap-4 sm:grid-cols-[1fr_6rem]">
        <TextField label="NIT (sin DV)" inputMode="numeric" value={c.nit} maxLength={15} onChange={set('nit')} error={fieldError(err, 'nit')} />
        <TextField label="DV" inputMode="numeric" value={c.dv} maxLength={1} onChange={set('dv')} error={fieldError(err, 'dv')} />
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField label="Teléfono" type="tel" value={c.telefono} maxLength={30} onChange={set('telefono')} error={fieldError(err, 'telefono')} />
        <TextField label="Correo" type="email" value={c.correo} onChange={set('correo')} error={fieldError(err, 'correo')} />
      </div>
      <div><Button type="submit" variant="primary" busy={busy}>Guardar empresa</Button></div>
    </form>
  )
}

/** Client-side check of a schedule; the server validates again. */
export function scheduleError(s: Schedule): string {
  for (const d of s.dias) {
    const name = DAYS[d.dia - 1]
    if (!/^\d{2}:\d{2}$/.test(d.inicio) || !/^\d{2}:\d{2}$/.test(d.fin)) return `${name}: use horas en formato HH:MM.`
    if (d.inicio >= d.fin) return `${name}: el inicio debe ser anterior al fin.`
  }
  return ''
}

function ScheduleForm({ initial }: { initial: Schedule }) {
  // One row per weekday; unchecked days keep their hours for re-checking.
  const [rows, setRows] = useState(() => DAYS.map((_, i) => {
    const d = initial.dias.find((x) => x.dia === i + 1)
    return { on: Boolean(d), inicio: d?.inicio ?? '08:00', fin: d?.fin ?? '18:00' }
  }))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  const value = (): Schedule => ({
    zona: initial.zona,
    dias: rows.flatMap((r, i) => (r.on ? [{ dia: i + 1, inicio: r.inicio, fin: r.fin }] : [])),
  })
  const update = (i: number, patch: Partial<(typeof rows)[number]>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)))

  async function submit(e: FormEvent) {
    e.preventDefault()
    setError('')
    setNotice('')
    const s = value()
    const msg = scheduleError(s)
    if (msg) return setError(msg)
    setBusy(true)
    try {
      await api.put('/settings/horario_laboral', s)
      setNotice('Horario guardado. Aplica a los tickets nuevos y a los cambios de prioridad.')
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} noValidate className="flex max-w-2xl flex-col gap-4">
      <p className="m-0 text-sm text-sub">Los ANS que no son 24/7 solo cuentan dentro de este horario. Zona horaria: {initial.zona}.</p>
      {error && <Alert>{error}</Alert>}
      {notice && <Alert tone="success">{notice}</Alert>}
      <ul className="m-0 flex list-none flex-col divide-y divide-line p-0">
        {rows.map((r, i) => (
          <li key={i} className="flex flex-wrap items-center gap-4 py-2">
            <Checkbox label={DAYS[i]} checked={r.on} onChange={(e) => update(i, { on: e.target.checked })} className="w-32" />
            <label className="flex items-center gap-2 text-sm text-sub">
              <span className="sr-only">Inicio del {DAYS_LOWER[i]}</span>
              <input type="time" value={r.inicio} disabled={!r.on} onChange={(e) => update(i, { inicio: e.target.value })} className="min-h-11 rounded-md border border-field bg-surface/70 px-3 text-sm text-ink disabled:opacity-50" />
            </label>
            <span aria-hidden="true" className="text-sub">a</span>
            <label className="flex items-center gap-2 text-sm text-sub">
              <span className="sr-only">Fin del {DAYS_LOWER[i]}</span>
              <input type="time" value={r.fin} disabled={!r.on} onChange={(e) => update(i, { fin: e.target.value })} className="min-h-11 rounded-md border border-field bg-surface/70 px-3 text-sm text-ink disabled:opacity-50" />
            </label>
          </li>
        ))}
      </ul>
      <div><Button type="submit" variant="primary" busy={busy}>Guardar horario</Button></div>
    </form>
  )
}

function SlaRow({ sla, onSaved }: { sla: Sla; onSaved: (items: Sla[]) => void }) {
  const label = PRIORITY_LABEL[sla.priority as Priority] ?? sla.priority
  const [resp, setResp] = useState(String(sla.response_minutes / 60))
  const [res, setRes] = useState(String(sla.resolution_minutes / 60))
  const [always, setAlways] = useState(sla.always)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function save() {
    setError('')
    const r1 = Math.round(Number(resp.replace(',', '.')) * 60)
    const r2 = Math.round(Number(res.replace(',', '.')) * 60)
    if (!(r1 > 0) || !(r2 > 0)) return setError('Escriba horas mayores que cero.')
    if (r1 > r2) return setError('La respuesta no puede tardar más que la solución.')
    setBusy(true)
    try {
      const r = await api.put<ListResponse<Sla>>(`/helpdesk/sla/${sla.priority}`, { priority: sla.priority, response_minutes: r1, resolution_minutes: r2, always })
      onSaved(r.items)
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy(false)
    }
  }

  const input = 'min-h-11 w-24 rounded-md border border-field bg-surface/70 px-3 text-sm text-ink'
  return (
    <tr>
      <th scope="row" className="font-medium">{label}</th>
      <td><input aria-label={`Respuesta (horas) de ${label}`} inputMode="decimal" value={resp} onChange={(e) => setResp(e.target.value)} className={input} /></td>
      <td><input aria-label={`Solución (horas) de ${label}`} inputMode="decimal" value={res} onChange={(e) => setRes(e.target.value)} className={input} /></td>
      <td><Checkbox label="24/7" aria-label={`24/7 en ${label}`} checked={always} onChange={(e) => setAlways(e.target.checked)} /></td>
      <td className="text-right">
        <Button onClick={save} busy={busy}>Guardar</Button>
        {error && <p role="alert" className="m-0 mt-1 text-xs text-danger">{error}</p>}
      </td>
    </tr>
  )
}

function CategoryRow({ category, onSaved }: { category: Category; onSaved: (c: Category) => void }) {
  const [name, setName] = useState(category.name)
  const [active, setActive] = useState(category.active)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function save() {
    setError('')
    setBusy(true)
    try {
      onSaved(await api.patch<Category>(`/helpdesk/categories/${category.id}`, { ...category, name: name.trim(), active }))
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <li className="flex flex-wrap items-center gap-3 py-2">
      <input aria-label={`Nombre de ${category.name}`} value={name} maxLength={80} onChange={(e) => setName(e.target.value)} className="min-h-11 min-w-0 flex-1 rounded-md border border-field bg-surface/70 px-3 text-sm text-ink" />
      <Checkbox label="Activa" aria-label={`${category.name} activa`} checked={active} onChange={(e) => setActive(e.target.checked)} />
      <Button onClick={save} busy={busy} disabled={name.trim() === category.name && active === category.active}>Guardar</Button>
      {error && <p role="alert" className="m-0 w-full text-xs text-danger">{error}</p>}
    </li>
  )
}

function HelpdeskSettings() {
  const [categories, setCategories] = useState<Category[] | null>(null)
  const [slas, setSlas] = useState<Sla[] | null>(null)
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    api.get<ListResponse<Category>>('/helpdesk/categories?include_inactive=true').then((r) => setCategories(r.items)).catch((e) => setError(errorMessage(e)))
    api.get<ListResponse<Sla>>('/helpdesk/sla').then((r) => setSlas(r.items)).catch((e) => setError(errorMessage(e)))
  }, [])

  async function add(e: FormEvent) {
    e.preventDefault()
    setError('')
    if (!name.trim()) return
    setBusy(true)
    try {
      const c = await api.post<Category>('/helpdesk/categories', { name: name.trim(), active: true, sort: (categories?.length ?? 0) + 1 })
      setCategories([...(categories ?? []), c])
      setName('')
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-col gap-6">
      {error && <Alert>{error}</Alert>}
      <Card title="Acuerdos de servicio (ANS)">
        <p className="mt-0 mb-4 text-sm text-sub">Tiempo máximo de primera respuesta y de solución por prioridad. Sin 24/7, cuentan solo en horario laboral.</p>
        {!slas ? <Skeleton rows={4} /> : (
          <TableWrap>
            <table className="data-table min-w-[620px]">
              <thead>
                <tr>
                  <th scope="col">Prioridad</th>
                  <th scope="col">Respuesta (horas)</th>
                  <th scope="col">Solución (horas)</th>
                  <th scope="col">Horario</th>
                  <th scope="col"><span className="sr-only">Acciones</span></th>
                </tr>
              </thead>
              <tbody>
                {slas.map((s) => <SlaRow key={s.priority + s.response_minutes + s.resolution_minutes + s.always} sla={s} onSaved={setSlas} />)}
              </tbody>
            </table>
          </TableWrap>
        )}
      </Card>
      <Card title="Categorías">
        {!categories ? <Skeleton rows={4} /> : (
          <>
            <ul className="m-0 flex list-none flex-col divide-y divide-line p-0">
              {categories.map((c) => (
                <CategoryRow key={c.id} category={c} onSaved={(saved) => setCategories(categories.map((x) => (x.id === saved.id ? saved : x)))} />
              ))}
            </ul>
            <form onSubmit={add} className="mt-4 flex flex-wrap items-end gap-3 border-t border-line pt-4">
              <TextField label="Nueva categoría" value={name} maxLength={80} onChange={(e) => setName(e.target.value)} className="min-w-60 flex-1" />
              <Button type="submit" busy={busy} disabled={!name.trim()}>Agregar</Button>
            </form>
          </>
        )}
      </Card>
    </div>
  )
}

type Tab = 'empresa' | 'horario' | 'mesa'

export function SettingsPage() {
  const { can } = useSession()
  const general = can('sistema.configuracion.editar')
  const desk = can('servicio.mesa.configurar')
  const tabs = ([['empresa', 'Empresa', general], ['horario', 'Horario laboral', general], ['mesa', 'Mesa de ayuda', desk]] as [Tab, string, boolean][]).filter((t) => t[2])
  const [tab, setTab] = useState<Tab | null>(null)
  const [settings, setSettings] = useState<{ empresa: Company; horario_laboral: Schedule } | null>(null)
  const [error, setError] = useState('')
  const current = tab && tabs.some((t) => t[0] === tab) ? tab : tabs[0]?.[0]

  useEffect(() => {
    if (!general) return
    api.get<{ empresa: Company; horario_laboral: Schedule }>('/settings').then(setSettings).catch((e) => setError(errorMessage(e)))
  }, [general])

  return (
    <>
      <PageHeader eyebrow="Gestión TIC" title="Configuración" text="Datos generales de la empresa y parámetros de los módulos." />
      <TicTabs />
      {error && <Alert>{error}</Alert>}
      {tabs.length > 1 && (
        <div role="tablist" aria-label="Secciones de configuración" className="flex gap-1">
          {tabs.map(([key, label]) => (
            <button
              key={key}
              type="button"
              role="tab"
              id={`tab-${key}`}
              aria-selected={current === key}
              aria-controls={`panel-${key}`}
              onClick={() => setTab(key)}
              className={'press min-h-10 cursor-pointer rounded-full px-4 text-sm ' + (current === key ? 'bg-brand-700 text-light' : 'text-sub hover:bg-brand/10 hover:text-ink')}
            >
              {label}
            </button>
          ))}
        </div>
      )}
      <div role={tabs.length > 1 ? 'tabpanel' : undefined} id={`panel-${current}`} aria-labelledby={tabs.length > 1 ? `tab-${current}` : undefined}>
        {current === 'mesa' ? <HelpdeskSettings /> : !settings ? <Card><Skeleton rows={5} /></Card> : (
          <Card title={current === 'empresa' ? 'Empresa' : 'Horario laboral'}>
            {current === 'empresa' ? <CompanyForm initial={settings.empresa} /> : <ScheduleForm initial={settings.horario_laboral} />}
          </Card>
        )}
      </div>
    </>
  )
}
