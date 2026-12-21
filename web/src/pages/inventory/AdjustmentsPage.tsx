import { useEffect, useState } from 'react'
import { api, errorMessage, query, type ListResponse } from '../../api'
import { useSession } from '../../auth/session'
import { Alert, Badge, Button, Card, Empty, PageHeader, Pager, SelectField, TableWrap } from '../../components/ui'
import { formatCOP } from '../catalog/types'
import { SectionTabs } from '../SectionTabs'
import { AdjustmentForm } from './AdjustmentForm'
import { ADJUSTMENT_STATUS, formatDateTime, formatQty, inMySedes, PERM, useBodegas, type Adjustment } from './types'
import { Skeleton } from '../../components/Loaders'

const PAGE = 20

const noteArea =
  'min-h-16 w-full rounded-md border border-brand-50 bg-white px-3.5 py-2 text-sm text-ink focus:border-brand'

function Decision({ a, onDone }: { a: Adjustment; onDone: () => void }) {
  const [note, setNote] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const id = `decision-${a.id}`

  async function decide(approve: boolean) {
    setError(null)
    setBusy(true)
    try {
      await api.post(`/inventory/adjustments/${a.id}/${approve ? 'approve' : 'reject'}`, { note: note.trim() })
      onDone()
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-col gap-2">
      {error && <Alert>{error}</Alert>}
      <label htmlFor={id} className="text-xs text-sub">Nota de la decisión (ajuste {a.number})</label>
      <textarea id={id} className={noteArea} value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} />
      <div className="flex flex-wrap gap-2">
        <Button variant="primary" disabled={busy} aria-label={`Aprobar ajuste ${a.number}`} onClick={() => decide(true)}>Aprobar</Button>
        <Button variant="danger" disabled={busy} aria-label={`Rechazar ajuste ${a.number}`} onClick={() => decide(false)}>Rechazar</Button>
      </div>
    </div>
  )
}

/**
 * Adjustments by status. A draft moves stock only once approved, and never
 * by the person who created it: the approve buttons are hidden for them
 * (the API also refuses it with self_approval).
 */
export function AdjustmentsPage() {
  const { me, can } = useSession()
  const bodegas = useBodegas()
  const [status, setStatus] = useState('borrador')
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState<{ items: Adjustment[]; total: number } | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [reload, setReload] = useState(0)

  useEffect(() => setOffset(0), [status])
  useEffect(() => {
    let live = true
    api.get<ListResponse<Adjustment>>('/inventory/adjustments' + query({ status, limit: PAGE, offset })).then(
      (r) => live && (setData({ items: r.items, total: r.total ?? r.items.length }), setError(null)),
      (e) => live && setError(errorMessage(e)),
    )
    return () => {
      live = false
    }
  }, [status, offset, reload])

  const refresh = () => setReload((n) => n + 1)

  return (
    <div className="flex flex-col gap-6">
      <PageHeader eyebrow="Operación" title="Ajustes de inventario">
        {can(PERM.ajustar) && !creating && <Button variant="primary" onClick={() => setCreating(true)}>Nuevo ajuste</Button>}
      </PageHeader>
      <SectionTabs />
      {creating && (
        <Card title="Nuevo ajuste" actions={<Button onClick={() => setCreating(false)}>Cancelar</Button>}>
          <AdjustmentForm bodegas={bodegas.mine} onSaved={() => (setCreating(false), setStatus('borrador'), refresh())} />
        </Card>
      )}
      <Card>
        <div className="max-w-xs">
          <SelectField label="Estado" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="borrador">Por aprobar</option>
            <option value="aprobado">Aprobados</option>
            <option value="rechazado">Rechazados</option>
            <option value="">Todos</option>
          </SelectField>
        </div>
        {error && <Alert>{error}</Alert>}
        {data === null ? (
          !error && <Skeleton rows={4} />
        ) : data.items.length === 0 ? (
          <Empty>No hay ajustes en este estado.</Empty>
        ) : (
          <ul className="m-0 flex list-none flex-col gap-4 p-0">
            {data.items.map((a) => {
              const mine = a.created_by === me?.user.id
              const canDecide = a.status === 'borrador' && can(PERM.aprobar) && inMySedes(me, a.sede_id)
              return (
                <li key={a.id} className="flex flex-col gap-3 rounded-md border border-brand-50 p-4">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="m-0 text-base font-medium">Ajuste {a.number} · {a.bodega_code}</h3>
                    <Badge tone={a.status === 'borrador' ? 'strong' : 'neutral'}>{ADJUSTMENT_STATUS[a.status] ?? a.status}</Badge>
                    <span className="text-xs text-sub">{formatDateTime(a.created_at)}</span>
                  </div>
                  <p className="m-0 text-sm">{a.reason}</p>
                  <TableWrap>
                    <table className="w-full border-collapse text-left text-sm">
                      <thead>
                        <tr className="border-b border-brand-50 text-xs text-sub">
                          <th className="py-2 pr-4 font-normal">SKU</th>
                          <th className="py-2 pr-4 font-normal">Producto</th>
                          <th className="py-2 pr-4 font-normal">Dirección</th>
                          <th className="py-2 pr-4 text-right font-normal">Cantidad</th>
                          <th className="py-2 text-right font-normal">Costo unitario</th>
                        </tr>
                      </thead>
                      <tbody>
                        {a.lines.map((l) => (
                          <tr key={l.line_no} className="border-b border-brand-50">
                            <td className="py-2 pr-4 font-mono text-xs">{l.sku}</td>
                            <td className="py-2 pr-4">{l.product_name}</td>
                            <td className="py-2 pr-4">{l.direction === 'entrada' ? 'Entrada' : 'Salida'}</td>
                            <td className="py-2 pr-4 text-right tabular-nums">{formatQty(l.qty)}</td>
                            <td className="py-2 text-right tabular-nums">{l.unit_cost ? formatCOP(l.unit_cost) : 'Promedio'}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </TableWrap>
                  {a.decision_note && <p className="m-0 text-sm text-sub">Nota: {a.decision_note}</p>}
                  {canDecide && (mine ? <p className="m-0 text-sm text-sub">Lo debe aprobar otra persona.</p> : <Decision a={a} onDone={refresh} />)}
                </li>
              )
            })}
          </ul>
        )}
        {data && <Pager offset={offset} limit={PAGE} total={data.total} onChange={setOffset} />}
      </Card>
    </div>
  )
}
