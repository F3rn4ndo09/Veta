import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage, query, type ListResponse } from '../api'
import { useSession } from '../auth/session'
import { Alert, Badge, Button, Card, Checkbox, Empty, fieldError, PageHeader, Pager, TableWrap, TextField } from '../components/ui'
import { Skeleton } from '../components/Loaders'

export interface Sede {
  id: string
  code: string
  name: string
  municipio_dane: string
  address: string
  phone: string | null
  active: boolean
}

const PAGE = 20
type Draft = { code: string; name: string; municipio_dane: string; address: string; phone: string; active: boolean }
const blank: Draft = { code: '', name: '', municipio_dane: '', address: '', phone: '', active: true }

function SedeForm({ sede, onSaved, onCancel }: { sede: Sede | null; onSaved: () => void; onCancel: () => void }) {
  const [d, setD] = useState<Draft>(
    sede ? { code: sede.code, name: sede.name, municipio_dane: sede.municipio_dane, address: sede.address, phone: sede.phone ?? '', active: sede.active } : blank,
  )
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const set = (k: keyof Draft) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setD({ ...d, [k]: e.target.type === 'checkbox' ? e.target.checked : e.target.value })

  async function submit(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    setBusy(true)
    try {
      if (sede) {
        await api.patch(`/sedes/${sede.id}`, { name: d.name, municipio_dane: d.municipio_dane, address: d.address, phone: d.phone, active: d.active })
      } else {
        await api.post('/sedes', { code: d.code, name: d.name, municipio_dane: d.municipio_dane, address: d.address, phone: d.phone })
      }
      onSaved()
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  const fields = ['code', 'name', 'municipio_dane', 'address', 'phone']
  return (
    <Card title={sede ? `Editar sede ${sede.code}` : 'Nueva sede'}>
      <form onSubmit={submit} className="grid grid-cols-1 gap-4 md:grid-cols-2" noValidate>
        {err && !fields.includes(err.code) && <div className="md:col-span-2"><Alert>{err.message}</Alert></div>}
        <TextField label="Código" value={d.code} onChange={(e) => setD({ ...d, code: e.target.value.toUpperCase() })} disabled={!!sede} required maxLength={3} hint={sede ? 'El código no se puede cambiar' : '3 letras mayúsculas, ej.: BAQ'} error={fieldError(err, 'code')} />
        <TextField label="Nombre" value={d.name} onChange={set('name')} required error={fieldError(err, 'name')} />
        <TextField label="Municipio (código DANE)" value={d.municipio_dane} onChange={set('municipio_dane')} inputMode="numeric" maxLength={5} required hint="5 dígitos, ej.: 08001" error={fieldError(err, 'municipio_dane')} />
        <TextField label="Dirección" value={d.address} onChange={set('address')} required error={fieldError(err, 'address')} />
        <TextField label="Teléfono" value={d.phone} onChange={set('phone')} type="tel" error={fieldError(err, 'phone')} />
        {sede && <Checkbox label="Sede activa" checked={d.active} onChange={set('active')} className="self-end" />}
        <div className="flex gap-3 md:col-span-2">
          <Button type="submit" variant="primary" disabled={busy}>{busy ? 'Guardando…' : 'Guardar'}</Button>
          <Button onClick={onCancel}>Cancelar</Button>
        </div>
      </form>
    </Card>
  )
}

export function SedesPage() {
  const { can } = useSession()
  const [items, setItems] = useState<Sede[] | null>(null)
  const [inactive, setInactive] = useState(false)
  const [offset, setOffset] = useState(0)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Sede | 'new' | null>(null)

  const load = useCallback(() => {
    setError('')
    api.get<ListResponse<Sede>>('/sedes' + query({ include_inactive: inactive || undefined }))
      .then((r) => setItems(r.items))
      .catch((e) => setError(errorMessage(e)))
  }, [inactive])
  useEffect(load, [load])

  const page = (items ?? []).slice(offset, offset + PAGE)
  return (
    <>
      <PageHeader eyebrow="Configuración" title="Sedes">
        {can('core.sedes.crear') && editing === null && <Button variant="primary" onClick={() => setEditing('new')}>+ Nueva sede</Button>}
      </PageHeader>
      {error && <Alert>{error}</Alert>}
      {editing !== null && (
        <SedeForm
          key={editing === 'new' ? 'new' : editing.id}
          sede={editing === 'new' ? null : editing}
          onCancel={() => setEditing(null)}
          onSaved={() => {
            setEditing(null)
            load()
          }}
        />
      )}
      <Card title="Sedes registradas" actions={<Checkbox label="Mostrar inactivas" checked={inactive} onChange={(e) => { setInactive(e.target.checked); setOffset(0) }} />}>
        {items === null ? <Skeleton /> : items.length === 0 ? <Empty>No hay sedes.</Empty> : (
          <>
            <TableWrap>
              <table className="data-table min-w-[720px]">
                <thead>
                  <tr>
                    <th scope="col">Código</th>
                    <th scope="col">Nombre</th>
                    <th scope="col">Municipio</th>
                    <th scope="col">Dirección</th>
                    <th scope="col">Teléfono</th>
                    <th scope="col">Estado</th>
                    {can('core.sedes.editar') && <th scope="col"><span className="sr-only">Acciones</span></th>}
                  </tr>
                </thead>
                <tbody>
                  {page.map((s) => (
                    <tr key={s.id}>
                      <th scope="row" className="font-medium">{s.code}</th>
                      <td>{s.name}</td>
                      <td>{s.municipio_dane}</td>
                      <td>{s.address}</td>
                      <td>{s.phone || '—'}</td>
                      <td><Badge tone={s.active ? 'neutral' : 'soft'}>{s.active ? 'Activa' : 'Inactiva'}</Badge></td>
                      {can('core.sedes.editar') && (
                        <td className="text-right"><Button onClick={() => setEditing(s)} aria-label={`Editar sede ${s.code}`}>Editar</Button></td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </TableWrap>
            <Pager offset={offset} limit={PAGE} total={items.length} onChange={setOffset} />
          </>
        )}
      </Card>
    </>
  )
}
