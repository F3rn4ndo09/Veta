import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { useSearchParams } from 'react-router'
import { api, ApiError, errorMessage, query, type ListResponse } from '../api'
import { useSession } from '../auth/session'
import { Alert, Badge, Button, Card, Checkbox, Empty, fieldError, PageHeader, Pager, SelectField, TableWrap, TextField } from '../components/ui'
import { Skeleton } from '../components/Loaders'

export interface Tercero {
  id: string
  doc_type: string
  doc_number: string
  dv: number | null
  person_type: 'natural' | 'juridica'
  first_name: string
  middle_name: string
  last_name: string
  second_last_name: string
  business_name: string
  trade_name: string
  display_name: string
  tax_responsibilities: string[]
  tax_regime: string
  municipio_dane: string
  address: string
  email: string
  invoice_email: string
  phone: string
  mobile: string
  is_customer: boolean
  is_supplier: boolean
  is_employee: boolean
  active: boolean
}

export const DOC_TYPES: [string, string, string][] = [
  ['13', 'Cédula de ciudadanía', 'CC'],
  ['31', 'NIT', 'NIT'],
  ['22', 'Cédula de extranjería', 'CE'],
  ['41', 'Pasaporte', 'PA'],
  ['12', 'Tarjeta de identidad', 'TI'],
  ['11', 'Registro civil', 'RC'],
  ['21', 'Tarjeta de extranjería', 'TE'],
  ['42', 'Documento de identificación extranjero', 'DE'],
  ['47', 'Permiso especial de permanencia (PEP)', 'PEP'],
  ['48', 'Permiso por protección temporal (PPT)', 'PPT'],
  ['50', 'NIT de otro país', 'NIT ext.'],
]
const docAbbr = (t: string) => DOC_TYPES.find((d) => d[0] === t)?.[2] ?? t
const RESPONSIBILITIES: [string, string][] = [
  ['O-13', 'O-13 Gran contribuyente'],
  ['O-15', 'O-15 Autorretenedor'],
  ['O-23', 'O-23 Agente de retención IVA'],
  ['O-47', 'O-47 Régimen simple de tributación'],
  ['R-99-PN', 'R-99-PN No aplica – Otros'],
]
const PAGE = 25

type Draft = Omit<Tercero, 'id' | 'dv' | 'display_name' | 'active'> & { dv: string; active: boolean }

function toDraft(t: Tercero | null): Draft {
  if (!t) {
    return {
      doc_type: '13', doc_number: '', dv: '', person_type: 'natural', first_name: '', middle_name: '', last_name: '', second_last_name: '',
      business_name: '', trade_name: '', tax_responsibilities: [], tax_regime: '', municipio_dane: '', address: '', email: '',
      invoice_email: '', phone: '', mobile: '', is_customer: true, is_supplier: false, is_employee: false, active: true,
    }
  }
  // Pick the writable fields only: the API rejects unknown ones (created_at…).
  return {
    doc_type: t.doc_type, doc_number: t.doc_number, dv: '', person_type: t.person_type, first_name: t.first_name,
    middle_name: t.middle_name, last_name: t.last_name, second_last_name: t.second_last_name, business_name: t.business_name,
    trade_name: t.trade_name, tax_responsibilities: [...t.tax_responsibilities], tax_regime: t.tax_regime,
    municipio_dane: t.municipio_dane, address: t.address, email: t.email, invoice_email: t.invoice_email, phone: t.phone,
    mobile: t.mobile, is_customer: t.is_customer, is_supplier: t.is_supplier, is_employee: t.is_employee, active: t.active,
  }
}

function TerceroForm({ tercero, onSaved, onCancel }: { tercero: Tercero | null; onSaved: (t: Tercero) => void; onCancel: () => void }) {
  const [d, setD] = useState<Draft>(() => toDraft(tercero))
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const text = (k: keyof Draft) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setD({ ...d, [k]: e.target.value })
  const flag = (k: keyof Draft) => (e: React.ChangeEvent<HTMLInputElement>) => setD({ ...d, [k]: e.target.checked })
  const fe = (f: string) => fieldError(err, f)
  const nit = d.doc_type === '31'

  async function submit(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    const dvTyped = d.dv.trim()
    if (dvTyped !== '' && !/^[0-9]$/.test(dvTyped)) {
      setErr(new ApiError(400, 'dv', 'El dígito de verificación debe ser un dígito de 0 a 9'))
      return
    }
    const { dv: _dv, active, ...fields } = d
    const body: Record<string, unknown> = { ...fields }
    if (nit && dvTyped !== '') body.dv = Number(dvTyped)
    if (tercero) body.active = active
    setBusy(true)
    try {
      const saved = tercero ? await api.patch<Tercero>(`/terceros/${tercero.id}`, body) : await api.post<Tercero>('/terceros', body)
      onSaved(saved)
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  const known = new Set(Object.keys(d).concat('dv_mismatch'))
  return (
    <Card title={tercero ? `Editar ${tercero.display_name}` : 'Nuevo tercero'}>
      <form onSubmit={submit} className="flex flex-col gap-6" noValidate>
        {err && !known.has(err.code) && <Alert>{err.message}</Alert>}
        <fieldset className="m-0 grid grid-cols-1 gap-4 border-0 p-0 md:grid-cols-[2fr_2fr_1fr]">
          <legend className="mb-3 font-serif text-lg">Documento</legend>
          <SelectField label="Tipo de documento" value={d.doc_type} onChange={text('doc_type')} error={fe('doc_type')}>
            {DOC_TYPES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
          </SelectField>
          <TextField label="Número" value={d.doc_number} onChange={text('doc_number')} required hint="Sin dígito de verificación" error={fe('doc_number')} />
          {nit ? (
            <TextField
              label="DV"
              value={d.dv}
              onChange={text('dv')}
              inputMode="numeric"
              maxLength={1}
              hint={tercero?.dv != null ? `Calculado: ${tercero.dv}` : 'Opcional: se calcula'}
              error={fe('dv') ?? (err?.code === 'dv_mismatch' ? err.message : undefined)}
            />
          ) : <div className="hidden md:block" />}
        </fieldset>

        <fieldset className="m-0 grid grid-cols-1 gap-4 border-0 p-0 md:grid-cols-2">
          <legend className="mb-3 font-serif text-lg">Identificación</legend>
          <SelectField label="Tipo de persona" value={d.person_type} onChange={text('person_type')} error={fe('person_type')}>
            <option value="natural">Persona natural</option>
            <option value="juridica">Persona jurídica</option>
          </SelectField>
          {d.person_type === 'juridica' ? (
            <TextField label="Razón social" value={d.business_name} onChange={text('business_name')} required error={fe('business_name')} />
          ) : <TextField label="Primer nombre" value={d.first_name} onChange={text('first_name')} required error={fe('first_name')} />}
          {d.person_type === 'natural' && (
            <>
              <TextField label="Segundo nombre" value={d.middle_name} onChange={text('middle_name')} error={fe('middle_name')} />
              <TextField label="Primer apellido" value={d.last_name} onChange={text('last_name')} required error={fe('last_name')} />
              <TextField label="Segundo apellido" value={d.second_last_name} onChange={text('second_last_name')} error={fe('second_last_name')} />
            </>
          )}
          <TextField label="Nombre comercial" value={d.trade_name} onChange={text('trade_name')} error={fe('trade_name')} />
        </fieldset>

        <fieldset className="m-0 grid grid-cols-1 gap-4 border-0 p-0 md:grid-cols-2">
          <legend className="mb-3 font-serif text-lg">Contacto</legend>
          <TextField label="Municipio (código DANE)" value={d.municipio_dane} onChange={text('municipio_dane')} inputMode="numeric" maxLength={5} hint="5 dígitos, ej.: 11001" error={fe('municipio_dane')} />
          <TextField label="Dirección" value={d.address} onChange={text('address')} error={fe('address')} />
          <TextField label="Correo electrónico" type="email" value={d.email} onChange={text('email')} error={fe('email')} />
          <TextField label="Correo para facturación" type="email" value={d.invoice_email} onChange={text('invoice_email')} error={fe('invoice_email')} />
          <TextField label="Teléfono" type="tel" value={d.phone} onChange={text('phone')} error={fe('phone')} />
          <TextField label="Celular" type="tel" value={d.mobile} onChange={text('mobile')} error={fe('mobile')} />
        </fieldset>

        <fieldset className="m-0 flex flex-col gap-2 border-0 p-0">
          <legend className="mb-3 font-serif text-lg">Información tributaria</legend>
          <TextField label="Régimen tributario" value={d.tax_regime} onChange={text('tax_regime')} error={fe('tax_regime')} className="md:max-w-md" />
          <span className="mt-2 text-xs text-sub">Responsabilidades (RUT)</span>
          <div className="flex flex-wrap gap-x-6">
            {RESPONSIBILITIES.map(([code, label]) => (
              <Checkbox
                key={code}
                label={label}
                checked={d.tax_responsibilities.includes(code)}
                onChange={(e) => setD({
                  ...d,
                  tax_responsibilities: e.target.checked ? [...d.tax_responsibilities, code] : d.tax_responsibilities.filter((c) => c !== code),
                })}
              />
            ))}
          </div>
          {fe('tax_responsibilities') && <span className="text-xs text-danger">{fe('tax_responsibilities')}</span>}
        </fieldset>

        <fieldset className="m-0 flex flex-col border-0 p-0">
          <legend className="mb-1 font-serif text-lg">Relación con Supellex</legend>
          <div className="flex flex-wrap gap-x-6">
            <Checkbox label="Cliente" checked={d.is_customer} onChange={flag('is_customer')} />
            <Checkbox label="Proveedor" checked={d.is_supplier} onChange={flag('is_supplier')} />
            <Checkbox label="Empleado" checked={d.is_employee} onChange={flag('is_employee')} />
            {tercero && <Checkbox label="Activo" checked={d.active} onChange={flag('active')} />}
          </div>
        </fieldset>

        <div className="flex gap-3">
          <Button type="submit" variant="primary" disabled={busy}>{busy ? 'Guardando…' : 'Guardar'}</Button>
          <Button onClick={onCancel}>Cancelar</Button>
        </div>
      </form>
    </Card>
  )
}

export function TercerosPage() {
  const { can } = useSession()
  const [params, setParams] = useSearchParams()
  const q = params.get('q') ?? ''
  const [search, setSearch] = useState(q)
  const [filters, setFilters] = useState({ is_customer: false, is_supplier: false, is_employee: false, include_inactive: false })
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState<{ items: Tercero[]; total: number } | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [editing, setEditing] = useState<Tercero | 'new' | null>(null)

  // A new q (e.g. from the header search) starts again at the first page.
  // Adjusted during render, so no request is made with the old offset.
  const [prevQ, setPrevQ] = useState(q)
  if (q !== prevQ) {
    setPrevQ(q)
    setSearch(q)
    setOffset(0)
  }

  const filterQuery = query({
    q,
    is_customer: filters.is_customer || undefined,
    is_supplier: filters.is_supplier || undefined,
    is_employee: filters.is_employee || undefined,
    include_inactive: filters.include_inactive || undefined,
  })

  const load = useCallback(() => {
    setError('')
    const sep = filterQuery ? '&' : '?'
    api.get<ListResponse<Tercero>>(`/terceros${filterQuery}${sep}limit=${PAGE}&offset=${offset}`)
      .then((r) => setData({ items: r.items, total: r.total ?? r.items.length }))
      .catch((e) => setError(errorMessage(e)))
  }, [filterQuery, offset])
  useEffect(load, [load])

  const toggle = (k: keyof typeof filters) => (e: React.ChangeEvent<HTMLInputElement>) => {
    setFilters({ ...filters, [k]: e.target.checked })
    setOffset(0)
  }

  return (
    <>
      <PageHeader eyebrow="Comercial" title="Terceros">
        {can('core.terceros.exportar') && (
          <a
            href={`/api/v1/terceros/export.csv${filterQuery}`}
            className="inline-flex min-h-11 items-center rounded-md border border-brand-50 bg-white px-4 text-[13px] font-medium text-brand-700 no-underline hover:border-brand"
          >
            Exportar CSV
          </a>
        )}
        {can('core.terceros.crear') && editing === null && <Button variant="primary" onClick={() => { setNotice(''); setEditing('new') }}>+ Nuevo tercero</Button>}
      </PageHeader>
      {notice && <Alert tone="success">{notice}</Alert>}
      {error && <Alert>{error}</Alert>}
      {editing !== null && (
        <TerceroForm
          key={editing === 'new' ? 'new' : editing.id}
          tercero={editing === 'new' ? null : editing}
          onCancel={() => setEditing(null)}
          onSaved={(t) => {
            setEditing(null)
            setNotice(`Tercero «${t.display_name}» guardado.` + (t.dv != null ? ` DV calculado: ${t.dv}.` : ''))
            load()
          }}
        />
      )}
      <Card>
        <form
          role="search"
          className="flex flex-wrap items-end gap-x-6 gap-y-2"
          onSubmit={(e) => {
            e.preventDefault()
            setOffset(0)
            setParams(search.trim() ? { q: search.trim() } : {})
          }}
        >
          <TextField label="Buscar por nombre o documento" type="search" value={search} onChange={(e) => setSearch(e.target.value)} className="min-w-64 flex-1" />
          <Button type="submit">Buscar</Button>
          <div className="flex flex-wrap gap-x-5">
            <Checkbox label="Clientes" checked={filters.is_customer} onChange={toggle('is_customer')} />
            <Checkbox label="Proveedores" checked={filters.is_supplier} onChange={toggle('is_supplier')} />
            <Checkbox label="Empleados" checked={filters.is_employee} onChange={toggle('is_employee')} />
            <Checkbox label="Incluir inactivos" checked={filters.include_inactive} onChange={toggle('include_inactive')} />
          </div>
        </form>
        {data === null ? <Skeleton /> : data.items.length === 0 ? <Empty>No se encontraron terceros.</Empty> : (
          <>
            <TableWrap>
              <table className="data-table min-w-[820px]">
                <thead>
                  <tr>
                    <th scope="col">Documento</th>
                    <th scope="col">Nombre</th>
                    <th scope="col">Relación</th>
                    <th scope="col">Municipio</th>
                    <th scope="col">Correo</th>
                    <th scope="col">Estado</th>
                    {can('core.terceros.editar') && <th scope="col"><span className="sr-only">Acciones</span></th>}
                  </tr>
                </thead>
                <tbody>
                  {data.items.map((t) => (
                    <tr key={t.id}>
                      <td className="whitespace-nowrap">
                        <span className="text-xs text-sub">{docAbbr(t.doc_type)}</span> {t.doc_number}
                        {t.dv != null && <span className="text-sub"> · DV {t.dv}</span>}
                      </td>
                      <th scope="row" className="font-medium">{t.display_name}</th>
                      <td>
                        <div className="flex flex-wrap gap-1">
                          {t.is_customer && <Badge>Cliente</Badge>}
                          {t.is_supplier && <Badge>Proveedor</Badge>}
                          {t.is_employee && <Badge>Empleado</Badge>}
                        </div>
                      </td>
                      <td>{t.municipio_dane || '—'}</td>
                      <td className="break-all">{t.email || '—'}</td>
                      <td><Badge tone={t.active ? 'neutral' : 'soft'}>{t.active ? 'Activo' : 'Inactivo'}</Badge></td>
                      {can('core.terceros.editar') && (
                        <td className="text-right"><Button onClick={() => { setNotice(''); setEditing(t) }} aria-label={`Editar ${t.display_name}`}>Editar</Button></td>
                      )}
                    </tr>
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
