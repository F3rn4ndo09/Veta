import { useEffect, useState } from 'react'
import { api, errorMessage, query, type ListResponse } from '../../api'
import { Alert, Card, Checkbox, Empty, PageHeader, Pager, SelectField, TableWrap, TextField } from '../../components/ui'
import { formatCOP } from '../catalog/types'
import { SectionTabs } from '../SectionTabs'
import { formatQty, useBodegas, type StockRow } from './types'
import { Skeleton } from '../../components/Loaders'

const PAGE = 50

/** Stock by bodega. The API already narrows rows to the user's sedes; the selector offers only those bodegas. */
export function StockPage() {
  const bodegas = useBodegas()
  const [bodega, setBodega] = useState('')
  const [q, setQ] = useState('')
  const [search, setSearch] = useState('')
  const [onlyWithStock, setOnlyWithStock] = useState(true)
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState<{ items: StockRow[]; total: number } | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const t = setTimeout(() => setSearch(q.trim()), 300)
    return () => clearTimeout(t)
  }, [q])
  useEffect(() => setOffset(0), [bodega, search, onlyWithStock])

  useEffect(() => {
    let live = true
    const qs = query({ bodega, q: search, only_with_stock: onlyWithStock ? 'true' : '', limit: PAGE, offset })
    api.get<ListResponse<StockRow>>('/inventory/stock' + qs).then(
      (r) => live && (setData({ items: r.items, total: r.total ?? r.items.length }), setError(null)),
      (e) => live && setError(errorMessage(e)),
    )
    return () => {
      live = false
    }
  }, [bodega, search, onlyWithStock, offset])

  const withCosts = data?.items.some((r) => r.avg_cost !== undefined) ?? false

  return (
    <div className="flex flex-col gap-6">
      <PageHeader eyebrow="Operación" title="Existencias" />
      <SectionTabs />
      <Card>
        <div className="grid grid-cols-1 items-end gap-4 md:grid-cols-[1fr_2fr_auto]">
          <SelectField label="Bodega" value={bodega} onChange={(e) => setBodega(e.target.value)}>
            <option value="">Todas mis bodegas</option>
            {bodegas.mine.map((b) => <option key={b.id} value={b.code}>{b.code} · {b.name}</option>)}
          </SelectField>
          <TextField label="Buscar por SKU o producto" type="search" value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off" />
          <Checkbox label="Solo con existencias" checked={onlyWithStock} onChange={(e) => setOnlyWithStock(e.target.checked)} />
        </div>
        {(error || bodegas.error) && <Alert>{error ?? bodegas.error}</Alert>}
        {data === null ? (
          !error && <Skeleton rows={4} />
        ) : data.items.length === 0 ? (
          <Empty>No hay existencias con estos filtros.</Empty>
        ) : (
          <TableWrap>
            <table className="w-full border-collapse text-left text-sm">
              <thead>
                <tr className="border-b border-brand-50 text-xs text-sub">
                  <th className="py-2 pr-4 font-normal">Producto</th>
                  <th className="py-2 pr-4 font-normal">SKU</th>
                  <th className="py-2 pr-4 font-normal">Bodega</th>
                  <th className="py-2 pr-4 text-right font-normal">Existencia</th>
                  <th className="py-2 pr-4 text-right font-normal">En tránsito</th>
                  {withCosts && <th className="py-2 pr-4 text-right font-normal">Costo promedio</th>}
                  {withCosts && <th className="py-2 text-right font-normal">Valor</th>}
                </tr>
              </thead>
              <tbody>
                {data.items.map((r) => (
                  <tr key={r.bodega_id + r.variant_id} className="border-b border-brand-50">
                    <td className="py-2 pr-4">{r.product_name}</td>
                    <td className="py-2 pr-4 font-mono text-xs">{r.sku}</td>
                    <td className="py-2 pr-4">{r.bodega_code}</td>
                    <td className="py-2 pr-4 text-right tabular-nums">{formatQty(r.on_hand)}</td>
                    <td className="py-2 pr-4 text-right tabular-nums">{formatQty(r.in_transit)}</td>
                    {withCosts && <td className="py-2 pr-4 text-right tabular-nums">{formatCOP(r.avg_cost)}</td>}
                    {withCosts && <td className="py-2 text-right tabular-nums">{formatCOP(r.value)}</td>}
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
