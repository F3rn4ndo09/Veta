import { useEffect, useState } from 'react'
import { api, errorMessage, query } from '../../api'
import { Alert, Button, Card, Empty, PageHeader, SelectField, TableWrap, TextField } from '../../components/ui'
import { formatCOP } from '../catalog/types'
import { SectionTabs } from '../SectionTabs'
import { formatDateTime, formatQty, KIND_LABELS, useBodegas, type Kardex, type VariantHit } from './types'
import { VariantPicker } from './VariantPicker'

/** Movements of one variant between two dates, with opening and closing balance; exportable to CSV. */
export function KardexPage() {
  const bodegas = useBodegas()
  const [variant, setVariant] = useState<VariantHit | null>(null)
  const [bodegaId, setBodegaId] = useState('')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [data, setData] = useState<Kardex | null>(null)
  const [error, setError] = useState<string | null>(null)

  const qs = variant ? query({ variant_id: variant.id, bodega_id: bodegaId, from, to }) : ''

  useEffect(() => {
    if (!variant) return
    let live = true
    setData(null)
    setError(null)
    api.get<Kardex>('/inventory/kardex' + qs).then((k) => live && setData(k), (e) => live && setError(errorMessage(e)))
    return () => {
      live = false
    }
  }, [variant, qs])

  const withCosts = data?.rows.some((r) => r.unit_cost !== undefined) ?? false

  return (
    <div className="flex flex-col gap-6">
      <PageHeader eyebrow="Operación" title="Kardex" />
      <SectionTabs />
      <Card>
        {variant ? (
          <div className="flex flex-wrap items-center gap-3">
            <p className="m-0 text-sm"><span className="font-mono text-xs">{variant.sku}</span> · {variant.product_name}</p>
            <Button onClick={() => (setVariant(null), setData(null))}>Cambiar producto</Button>
          </div>
        ) : (
          <VariantPicker verb="Elegir" onPick={setVariant} />
        )}
        <div className="grid grid-cols-1 items-end gap-4 md:grid-cols-3">
          <SelectField label="Bodega" value={bodegaId} onChange={(e) => setBodegaId(e.target.value)}>
            <option value="">Todas mis bodegas</option>
            {bodegas.mine.map((b) => <option key={b.id} value={b.id}>{b.code} · {b.name}</option>)}
          </SelectField>
          <TextField label="Desde" type="date" hint="Vacío: un mes antes de la fecha final" value={from} onChange={(e) => setFrom(e.target.value)} />
          <TextField label="Hasta" type="date" hint="Vacío: hoy" value={to} onChange={(e) => setTo(e.target.value)} />
        </div>
      </Card>
      {error && <Alert>{error}</Alert>}
      {variant && data && (
        <Card
          title={`Saldo inicial ${formatQty(data.opening)} · saldo final ${formatQty(data.closing)}`}
          actions={<a href={'/api/v1/inventory/kardex.csv' + qs} download className="text-sm text-brand-700 underline-offset-2 hover:underline">Exportar CSV</a>}
        >
          {data.rows.length === 0 ? (
            <Empty>Sin movimientos en el periodo.</Empty>
          ) : (
            <TableWrap>
              <table className="w-full border-collapse text-left text-sm">
                <thead>
                  <tr className="border-b border-brand-50 text-xs text-sub">
                    <th className="py-2 pr-4 font-normal">Fecha</th>
                    <th className="py-2 pr-4 font-normal">Movimiento</th>
                    <th className="py-2 pr-4 font-normal">Bodega</th>
                    <th className="py-2 pr-4 text-right font-normal">Cantidad</th>
                    <th className="py-2 pr-4 text-right font-normal">Saldo</th>
                    {withCosts && <th className="py-2 text-right font-normal">Costo unitario</th>}
                  </tr>
                </thead>
                <tbody>
                  {data.rows.map((r, i) => (
                    <tr key={i} className="border-b border-brand-50">
                      <td className="py-2 pr-4 whitespace-nowrap">{formatDateTime(r.at)}</td>
                      <td className="py-2 pr-4">{KIND_LABELS[r.kind] ?? r.kind}</td>
                      <td className="py-2 pr-4">{r.bodega_code}</td>
                      <td className="py-2 pr-4 text-right tabular-nums">{formatQty(r.qty)}</td>
                      <td className="py-2 pr-4 text-right tabular-nums">{formatQty(r.balance)}</td>
                      {withCosts && <td className="py-2 text-right tabular-nums">{formatCOP(r.unit_cost)}</td>}
                    </tr>
                  ))}
                </tbody>
              </table>
            </TableWrap>
          )}
        </Card>
      )}
    </div>
  )
}
