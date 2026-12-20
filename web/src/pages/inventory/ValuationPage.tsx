import { useEffect, useState } from 'react'
import { api, errorMessage, query } from '../../api'
import { Alert, Card, PageHeader, TableWrap, TextField } from '../../components/ui'
import { formatCOP } from '../catalog/types'
import { SectionTabs } from '../SectionTabs'
import type { Valuation, ValuationLine } from './types'

function Lines({ caption, lines }: { caption: string; lines: ValuationLine[] }) {
  return (
    <TableWrap>
      <table className="w-full border-collapse text-left text-sm">
        <caption className="pb-2 text-left text-xs text-sub">{caption}</caption>
        <thead>
          <tr className="border-b border-brand-50 text-xs text-sub">
            <th className="py-2 pr-4 font-normal">Código</th>
            <th className="py-2 pr-4 font-normal">Nombre</th>
            <th className="py-2 pr-4 text-right font-normal">En bodega</th>
            <th className="py-2 pr-4 text-right font-normal">En tránsito</th>
            <th className="py-2 text-right font-normal">Total</th>
          </tr>
        </thead>
        <tbody>
          {lines.map((l) => (
            <tr key={l.code} className="border-b border-brand-50">
              <td className="py-2 pr-4 font-mono text-xs">{l.code}</td>
              <td className="py-2 pr-4">{l.name ?? ''}</td>
              <td className="py-2 pr-4 text-right tabular-nums">{formatCOP(l.on_hand_value)}</td>
              <td className="py-2 pr-4 text-right tabular-nums">{formatCOP(l.in_transit_value)}</td>
              <td className="py-2 text-right tabular-nums">{formatCOP(l.total)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </TableWrap>
  )
}

/** Inventory value at a date (weighted average cost), by bodega and by category. Needs operacion.catalogo.costos. */
export function ValuationPage() {
  const [at, setAt] = useState('')
  const [data, setData] = useState<Valuation | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let live = true
    api.get<Valuation>('/inventory/valuation' + query({ at })).then((v) => live && (setData(v), setError(null)), (e) => live && setError(errorMessage(e)))
    return () => {
      live = false
    }
  }, [at])

  return (
    <div className="flex flex-col gap-6">
      <PageHeader eyebrow="Operación" title="Valorización del inventario" />
      <SectionTabs />
      <Card>
        <div className="max-w-xs">
          <TextField label="Fecha de corte" type="date" hint="Vacío: hoy" value={at} onChange={(e) => setAt(e.target.value)} />
        </div>
        {error && <Alert>{error}</Alert>}
        {data && (
          <dl className="m-0 grid grid-cols-1 gap-4 sm:grid-cols-3">
            <div><dt className="text-xs text-sub">En bodega</dt><dd className="m-0 text-lg tabular-nums">{formatCOP(data.on_hand_value)}</dd></div>
            <div><dt className="text-xs text-sub">En tránsito</dt><dd className="m-0 text-lg tabular-nums">{formatCOP(data.in_transit_value)}</dd></div>
            <div><dt className="text-xs text-sub">Total al {data.at}</dt><dd className="m-0 text-lg font-medium tabular-nums">{formatCOP(data.total)}</dd></div>
          </dl>
        )}
      </Card>
      {data && (
        <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <Card><Lines caption="Por bodega" lines={data.by_bodega} /></Card>
          <Card><Lines caption="Por categoría" lines={data.by_category} /></Card>
        </div>
      )}
    </div>
  )
}
