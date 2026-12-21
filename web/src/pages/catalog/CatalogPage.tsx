import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { api, errorMessage, query, type ListResponse } from '../../api'
import { useSession } from '../../auth/session'
import { Alert, Badge, Card, Empty, PageHeader, Pager, SelectField, TableWrap, TextField } from '../../components/ui'
import { SectionTabs } from '../SectionTabs'
import { ITEM_TYPES, itemTypeLabel, PERM, type Category, type ProductSummary } from './types'
import { Skeleton } from '../../components/Loaders'

const PAGE = 20
const DEBOUNCE_MS = 300

/** value, updated only after it stops changing for ms. */
function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

const linkButton =
  'inline-flex min-h-11 items-center justify-center rounded-md border px-4 text-[13px] font-medium no-underline'

export function CatalogPage() {
  const { can } = useSession()
  const [categories, setCategories] = useState<Category[]>([])
  const [q, setQ] = useState('')
  const [category, setCategory] = useState('')
  const [itemType, setItemType] = useState('')
  const [published, setPublished] = useState('')
  const [active, setActive] = useState('true')
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState<{ items: ProductSummary[]; total: number } | null>(null)
  const [error, setError] = useState<string | null>(null)
  const search = useDebounced(q.trim(), DEBOUNCE_MS)

  useEffect(() => {
    api.get<ListResponse<Category>>('/catalog/categories').then((r) => setCategories(r.items), (e) => setError(errorMessage(e)))
  }, [])

  // A new filter starts again from the first page.
  useEffect(() => setOffset(0), [search, category, itemType, published, active])

  useEffect(() => {
    let live = true
    const qs = query({ q: search, category_id: category, item_type: itemType, published, active, limit: PAGE, offset })
    api.get<ListResponse<ProductSummary>>('/catalog/products' + qs).then(
      (r) => live && setData({ items: r.items, total: r.total ?? r.items.length }),
      (e) => live && setError(errorMessage(e)),
    )
    return () => {
      live = false
    }
  }, [search, category, itemType, published, active, offset])

  return (
    <div className="flex flex-col gap-6">
      <PageHeader eyebrow="Operación" title="Catálogo">
        <Link to="/catalogo/categorias" className={linkButton + ' border-brand-50 bg-white text-brand-700 hover:border-brand'}>Categorías</Link>
        {can(PERM.crear) && (
          <Link to="/catalogo/nuevo" className={linkButton + ' border-transparent bg-brand text-white hover:bg-brand-600'}>Nuevo producto</Link>
        )}
      </PageHeader>
      <SectionTabs />
      <Card>
        <div className="grid grid-cols-1 gap-4 md:grid-cols-[2fr_1fr_1fr_1fr_1fr]">
          <TextField label="Buscar por nombre o SKU" type="search" value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off" />
          <SelectField label="Categoría" value={category} onChange={(e) => setCategory(e.target.value)}>
            <option value="">Todas</option>
            {categories.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </SelectField>
          <SelectField label="Tipo" value={itemType} onChange={(e) => setItemType(e.target.value)}>
            <option value="">Todos</option>
            {ITEM_TYPES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
          </SelectField>
          <SelectField label="Publicado" value={published} onChange={(e) => setPublished(e.target.value)}>
            <option value="">Todos</option>
            <option value="true">Publicados</option>
            <option value="false">No publicados</option>
          </SelectField>
          <SelectField label="Estado" value={active} onChange={(e) => setActive(e.target.value)}>
            <option value="true">Activos</option>
            <option value="false">Inactivos</option>
            <option value="">Todos</option>
          </SelectField>
        </div>
        {error && <Alert>{error}</Alert>}
        {data === null ? (
          <Skeleton rows={4} />
        ) : data.items.length === 0 ? (
          <Empty>No hay productos con estos filtros.</Empty>
        ) : (
          <TableWrap>
            <table className="w-full border-collapse text-left text-sm">
              <thead>
                <tr className="border-b border-brand-50 text-xs text-sub">
                  <th className="py-2 pr-4 font-normal">Producto</th>
                  <th className="py-2 pr-4 font-normal">SKU</th>
                  <th className="py-2 pr-4 font-normal">Categoría</th>
                  <th className="py-2 pr-4 font-normal">Tipo</th>
                  <th className="py-2 font-normal">Estado</th>
                </tr>
              </thead>
              <tbody>
                {data.items.map((p) => (
                  <tr key={p.id} className="border-b border-brand-50 align-top">
                    <td className="py-3 pr-4">
                      <Link to={`/catalogo/${p.id}`} className="font-medium text-brand-700 underline-offset-2 hover:underline">{p.name}</Link>
                    </td>
                    <td className="py-3 pr-4 font-mono text-xs">
                      {p.skus.slice(0, 3).map((s) => <div key={s}>{s}</div>)}
                      {p.skus.length > 3 && <div className="text-sub">y {p.skus.length - 3} más</div>}
                    </td>
                    <td className="py-3 pr-4">{p.category_name}</td>
                    <td className="py-3 pr-4">{itemTypeLabel(p.item_type)}</td>
                    <td className="flex flex-wrap gap-1.5 py-3">
                      {p.published && <Badge tone="strong">Publicado</Badge>}
                      {!p.active && <Badge>Inactivo</Badge>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TableWrap>
        )}
        {data && <Pager offset={offset} limit={PAGE} total={data.total} onChange={setOffset} />}
      </Card>
    </div>
  )
}
