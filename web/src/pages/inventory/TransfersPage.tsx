import { useEffect, useState } from 'react'
import { api, errorMessage, query, type ListResponse } from '../../api'
import { useSession } from '../../auth/session'
import { Alert, Badge, Button, Card, Empty, PageHeader, Pager, SelectField, TableWrap } from '../../components/ui'
import { SectionTabs } from '../SectionTabs'
import { TransferForm } from './TransferForm'
import { formatDateTime, formatQty, inMySedes, PERM, TRANSFER_STATUS, useBodegas, type Transfer } from './types'
import { Skeleton } from '../../components/Loaders'

const PAGE = 20

/**
 * Transfers between bodegas. Receiving is done by the destination sede and
 * cancelling by the origin sede; the buttons appear only there. The view
 * "En tránsito hacia mi sede" lists what is on its way to the user.
 */
export function TransfersPage() {
  const { me, can } = useSession()
  const bodegas = useBodegas()
  const [view, setView] = useState<'todos' | 'entrantes'>('todos')
  const [status, setStatus] = useState('')
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState<{ items: Transfer[]; total: number } | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [reload, setReload] = useState(0)

  const effectiveStatus = view === 'entrantes' ? 'despachado' : status
  useEffect(() => setOffset(0), [view, status])
  useEffect(() => {
    let live = true
    api.get<ListResponse<Transfer>>('/inventory/transfers' + query({ status: effectiveStatus, limit: PAGE, offset })).then(
      (r) => live && (setData({ items: r.items, total: r.total ?? r.items.length }), setError(null)),
      (e) => live && setError(errorMessage(e)),
    )
    return () => {
      live = false
    }
  }, [effectiveStatus, offset, reload])

  const refresh = () => setReload((n) => n + 1)

  async function act(t: Transfer, receive: boolean) {
    if (!receive && !window.confirm(`¿Anular el traslado ${t.number}? Las cantidades vuelven a ${t.from_code}.`)) return
    setError(null)
    try {
      await api.post(`/inventory/transfers/${t.id}/${receive ? 'receive' : 'cancel'}`)
      refresh()
    } catch (e) {
      setError(errorMessage(e))
    }
  }

  // The "towards my sede" view filters the page client-side: the API lists
  // transfers touching any of the user's bodegas, in either direction.
  const items = (data?.items ?? []).filter((t) => view === 'todos' || inMySedes(me, t.to_sede_id))
  const tab = (v: typeof view, label: string) => (
    <Button variant={view === v ? 'primary' : 'secondary'} aria-pressed={view === v} onClick={() => setView(v)}>{label}</Button>
  )

  return (
    <div className="flex flex-col gap-6">
      <PageHeader eyebrow="Operación" title="Traslados">
        {can(PERM.trasladar) && !creating && <Button variant="primary" onClick={() => setCreating(true)}>Nuevo traslado</Button>}
      </PageHeader>
      <SectionTabs />
      {creating && (
        <Card title="Nuevo traslado" actions={<Button onClick={() => setCreating(false)}>Cancelar</Button>}>
          <TransferForm origins={bodegas.mine} destinations={bodegas.all} onSaved={() => (setCreating(false), refresh())} />
        </Card>
      )}
      <Card>
        <div className="flex flex-wrap items-end gap-3">
          {tab('todos', 'Todos')}
          {tab('entrantes', 'En tránsito hacia mi sede')}
          {view === 'todos' && (
            <div className="w-56">
              <SelectField label="Estado" value={status} onChange={(e) => setStatus(e.target.value)}>
                <option value="">Todos</option>
                <option value="despachado">En tránsito</option>
                <option value="recibido">Recibidos</option>
                <option value="anulado">Anulados</option>
              </SelectField>
            </div>
          )}
        </div>
        {error && <Alert>{error}</Alert>}
        {data === null ? (
          !error && <Skeleton rows={4} />
        ) : items.length === 0 ? (
          <Empty>No hay traslados en esta vista.</Empty>
        ) : (
          <ul className="m-0 flex list-none flex-col gap-4 p-0">
            {items.map((t) => {
              const open = t.status === 'despachado' && can(PERM.trasladar)
              return (
                <li key={t.id} className="flex flex-col gap-3 rounded-md border border-brand-50 p-4">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="m-0 text-base font-medium">Traslado {t.number} · {t.from_code} → {t.to_code}</h3>
                    <Badge tone={t.status === 'despachado' ? 'strong' : 'neutral'}>{TRANSFER_STATUS[t.status] ?? t.status}</Badge>
                    <span className="text-xs text-sub">Despachado {formatDateTime(t.dispatched_at)}</span>
                  </div>
                  {t.note && <p className="m-0 text-sm">{t.note}</p>}
                  <TableWrap>
                    <table className="w-full border-collapse text-left text-sm">
                      <thead>
                        <tr className="border-b border-brand-50 text-xs text-sub">
                          <th className="py-2 pr-4 font-normal">SKU</th>
                          <th className="py-2 pr-4 font-normal">Producto</th>
                          <th className="py-2 text-right font-normal">Cantidad</th>
                        </tr>
                      </thead>
                      <tbody>
                        {t.lines.map((l) => (
                          <tr key={l.line_no} className="border-b border-brand-50">
                            <td className="py-2 pr-4 font-mono text-xs">{l.sku}</td>
                            <td className="py-2 pr-4">{l.product_name}</td>
                            <td className="py-2 text-right tabular-nums">{formatQty(l.qty)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </TableWrap>
                  {open && (
                    <div className="flex flex-wrap gap-2">
                      {inMySedes(me, t.to_sede_id) && (
                        <Button variant="primary" aria-label={`Recibir traslado ${t.number}`} onClick={() => act(t, true)}>Recibir</Button>
                      )}
                      {inMySedes(me, t.from_sede_id) && (
                        <Button variant="danger" aria-label={`Anular traslado ${t.number}`} onClick={() => act(t, false)}>Anular</Button>
                      )}
                    </div>
                  )}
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
