import { useEffect, useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { api, ApiError, errorMessage, type ListResponse } from '../../api'
import { useSession } from '../../auth/session'
import { Alert, Badge, Button, Card, Empty, fieldError, PageHeader, SelectField, TableWrap, TextField } from '../../components/ui'
import { SectionTabs } from '../SectionTabs'
import { PERM, type Category } from './types'
import { Skeleton } from '../../components/Loaders'

/** Category list with create and activate/deactivate. The code is fixed once created: it is part of every SKU. */
export function CategoriesPage() {
  const { can } = useSession()
  const editable = can(PERM.editar)
  const [items, setItems] = useState<Category[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [reload, setReload] = useState(0)
  const [code, setCode] = useState('')
  const [name, setName] = useState('')
  const [parentId, setParentId] = useState('')
  const [position, setPosition] = useState('0')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    api.get<ListResponse<Category>>('/catalog/categories?include_inactive=true').then((r) => setItems(r.items), (e) => setError(errorMessage(e)))
  }, [reload])

  async function create(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    setBusy(true)
    try {
      await api.post('/catalog/categories', {
        code: code.trim().toUpperCase(), name: name.trim(), parent_id: parentId || null, position: Number(position) || 0,
      })
      setCode('')
      setName('')
      setParentId('')
      setPosition('0')
      setReload((n) => n + 1)
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  async function toggle(c: Category) {
    setError(null)
    try {
      await api.patch(`/catalog/categories/${c.id}`, { active: !c.active })
      setReload((n) => n + 1)
    } catch (e) {
      setError(errorMessage(e))
    }
  }

  const parentName = (id: string | null) => (id ? items?.find((c) => c.id === id)?.name ?? '' : '')
  const general = err && !['code', 'name', 'parent_id', 'position'].includes(err.code) ? err.message : null

  return (
    <div className="flex flex-col gap-6">
      <PageHeader eyebrow="Catálogo" title="Categorías">
        <Link to="/catalogo" className="text-sm text-brand-700 underline-offset-2 hover:underline">Volver al catálogo</Link>
      </PageHeader>
      <SectionTabs />
      <Card>
        {error && <Alert>{error}</Alert>}
        {items === null ? (
          <Skeleton rows={4} />
        ) : items.length === 0 ? (
          <Empty>Aún no hay categorías.</Empty>
        ) : (
          <TableWrap>
            <table className="w-full border-collapse text-left text-sm">
              <thead>
                <tr className="border-b border-brand-50 text-xs text-sub">
                  <th className="py-2 pr-4 font-normal">Código</th>
                  <th className="py-2 pr-4 font-normal">Nombre</th>
                  <th className="py-2 pr-4 font-normal">Padre</th>
                  <th className="py-2 pr-4 font-normal">Posición</th>
                  <th className="py-2 font-normal">Estado</th>
                </tr>
              </thead>
              <tbody>
                {items.map((c) => (
                  <tr key={c.id} className="border-b border-brand-50">
                    <td className="py-2 pr-4 font-mono text-xs">{c.code}</td>
                    <td className="py-2 pr-4">{c.name}</td>
                    <td className="py-2 pr-4">{parentName(c.parent_id)}</td>
                    <td className="py-2 pr-4 tabular-nums">{c.position}</td>
                    <td className="py-2">
                      <div className="flex flex-wrap items-center gap-2">
                        {c.active ? <Badge tone="soft">Activa</Badge> : <Badge>Inactiva</Badge>}
                        {editable && <Button onClick={() => toggle(c)}>{c.active ? `Desactivar ${c.name}` : `Activar ${c.name}`}</Button>}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TableWrap>
        )}
      </Card>
      {editable && (
        <Card title="Nueva categoría">
          <form aria-label="Nueva categoría" onSubmit={create} noValidate className="grid grid-cols-1 items-end gap-4 md:grid-cols-[1fr_2fr_2fr_1fr_auto]">
            {general && <div className="md:col-span-5"><Alert>{general}</Alert></div>}
            <TextField label="Código" hint="3 letras; va en el SKU" maxLength={3} value={code} onChange={(e) => setCode(e.target.value)}
              error={fieldError(err, 'code')} autoComplete="off" />
            <TextField label="Nombre" value={name} onChange={(e) => setName(e.target.value)} error={fieldError(err, 'name')} />
            <SelectField label="Categoría padre" value={parentId} onChange={(e) => setParentId(e.target.value)} error={fieldError(err, 'parent_id')}>
              <option value="">Ninguna</option>
              {(items ?? []).filter((c) => c.active).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
            </SelectField>
            <TextField label="Posición" inputMode="numeric" value={position} onChange={(e) => setPosition(e.target.value)} error={fieldError(err, 'position')} />
            <Button type="submit" variant="primary" disabled={busy}>Crear categoría</Button>
          </form>
        </Card>
      )}
    </div>
  )
}
