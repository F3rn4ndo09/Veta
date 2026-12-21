import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage, query, type ListResponse } from '../api'
import { useSession } from '../auth/session'
import { Alert, Badge, Button, Card, Checkbox, Empty, fieldError, PageHeader, SelectField, TableWrap, TextField } from '../components/ui'
import type { Bodega } from './inventory/types'
import type { Sede } from './SedesPage'
import { Skeleton } from '../components/Loaders'

function BodegaForm({ bodega, onSaved, onCancel }: { bodega: Bodega | null; onSaved: () => void; onCancel: () => void }) {
  const [sedes, setSedes] = useState<Sede[]>([])
  const [sedeId, setSedeId] = useState(bodega?.sede_id ?? '')
  const [code, setCode] = useState(bodega?.code ?? '')
  const [name, setName] = useState(bodega?.name ?? '')
  const [active, setActive] = useState(bodega?.active ?? true)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (bodega) return
    api.get<ListResponse<Sede>>('/sedes').then((r) => setSedes(r.items), (e) => setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e))))
  }, [bodega])

  async function submit(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    setBusy(true)
    try {
      if (bodega) {
        await api.patch(`/bodegas/${bodega.id}`, { name, active })
      } else {
        await api.post('/bodegas', { code: code.trim().toUpperCase(), name: name.trim(), sede_id: sedeId })
      }
      onSaved()
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  const fields = ['code', 'name', 'sede_id']
  const sede = sedes.find((s) => s.id === sedeId)
  return (
    <Card title={bodega ? `Editar bodega ${bodega.code}` : 'Nueva bodega'}>
      <form onSubmit={submit} className="grid grid-cols-1 gap-4 md:grid-cols-3" noValidate>
        {err && !fields.includes(err.code) && <div className="md:col-span-3"><Alert>{err.message}</Alert></div>}
        {!bodega && (
          <SelectField label="Sede" value={sedeId} onChange={(e) => setSedeId(e.target.value)} error={fieldError(err, 'sede_id')}>
            <option value="">Elija una</option>
            {sedes.filter((s) => s.active).map((s) => <option key={s.id} value={s.id}>{s.code} · {s.name}</option>)}
          </SelectField>
        )}
        <TextField label="Código" value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} disabled={!!bodega} maxLength={14}
          hint={bodega ? 'El código no se puede cambiar' : `Sede, guion y de 2 a 10 letras o dígitos, ej.: ${sede?.code ?? 'BAQ'}-TALLER`}
          error={fieldError(err, 'code')} autoComplete="off" />
        <TextField label="Nombre" value={name} onChange={(e) => setName(e.target.value)} error={fieldError(err, 'name')} maxLength={120} />
        {bodega && <Checkbox label="Bodega activa" checked={active} onChange={(e) => setActive(e.target.checked)} className="self-end" />}
        <div className="flex gap-3 md:col-span-3">
          <Button type="submit" variant="primary" disabled={busy}>{busy ? 'Guardando…' : 'Guardar'}</Button>
          <Button onClick={onCancel}>Cancelar</Button>
        </div>
      </form>
    </Card>
  )
}

/** Bodegas by sede (at least one per sede). A bodega with stock or transfers in transit cannot be deactivated. */
export function BodegasPage() {
  const { can } = useSession()
  const [items, setItems] = useState<Bodega[] | null>(null)
  const [inactive, setInactive] = useState(false)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Bodega | 'new' | null>(null)
  const editable = can('core.bodegas.editar')

  const load = useCallback(() => {
    setError('')
    api.get<ListResponse<Bodega>>('/bodegas' + query({ include_inactive: inactive || undefined }))
      .then((r) => setItems(r.items))
      .catch((e) => setError(errorMessage(e)))
  }, [inactive])
  useEffect(load, [load])

  return (
    <>
      <PageHeader eyebrow="Configuración" title="Bodegas">
        {editable && editing === null && <Button variant="primary" onClick={() => setEditing('new')}>+ Nueva bodega</Button>}
      </PageHeader>
      {error && <Alert>{error}</Alert>}
      {editing !== null && (
        <BodegaForm
          key={editing === 'new' ? 'new' : editing.id}
          bodega={editing === 'new' ? null : editing}
          onCancel={() => setEditing(null)}
          onSaved={() => {
            setEditing(null)
            load()
          }}
        />
      )}
      <Card title="Bodegas registradas" actions={<Checkbox label="Mostrar inactivas" checked={inactive} onChange={(e) => setInactive(e.target.checked)} />}>
        {items === null ? <Skeleton /> : items.length === 0 ? <Empty>No hay bodegas.</Empty> : (
          <TableWrap>
            <table className="data-table min-w-[560px]">
              <thead>
                <tr>
                  <th scope="col">Código</th>
                  <th scope="col">Nombre</th>
                  <th scope="col">Sede</th>
                  <th scope="col">Estado</th>
                  {editable && <th scope="col"><span className="sr-only">Acciones</span></th>}
                </tr>
              </thead>
              <tbody>
                {items.map((b) => (
                  <tr key={b.id}>
                    <th scope="row" className="font-medium">{b.code}</th>
                    <td>{b.name}</td>
                    <td>{b.sede_code}</td>
                    <td><Badge tone={b.active ? 'neutral' : 'soft'}>{b.active ? 'Activa' : 'Inactiva'}</Badge></td>
                    {editable && (
                      <td className="text-right"><Button onClick={() => setEditing(b)} aria-label={`Editar bodega ${b.code}`}>Editar</Button></td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </TableWrap>
        )}
      </Card>
    </>
  )
}
