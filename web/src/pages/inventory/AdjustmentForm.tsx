import { useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../../api'
import { Alert, Button, fieldError, SelectField, TextField } from '../../components/ui'
import type { Adjustment, Bodega, VariantHit } from './types'
import { VariantPicker } from './VariantPicker'

interface Line {
  variant: VariantHit
  direction: 'entrada' | 'salida'
  qty: string
  unitCost: string
}

interface Props {
  /** Bodegas the user may adjust (those of their sedes). */
  bodegas: Bodega[]
  onSaved: (a: Adjustment) => void
}

/**
 * New adjustment in draft: bodega, reason and lines. Entries need a unit
 * cost (it feeds the weighted average); exits leave at the average. Another
 * person approves it before stock moves.
 */
export function AdjustmentForm({ bodegas, onSaved }: Props) {
  const [bodegaId, setBodegaId] = useState('')
  const [reason, setReason] = useState('')
  const [lines, setLines] = useState<Line[]>([])
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const fe = (f: string) => fieldError(err, f)

  const update = (i: number, patch: Partial<Line>) => setLines((ls) => ls.map((l, j) => (j === i ? { ...l, ...patch } : l)))

  async function submit(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    setBusy(true)
    try {
      const a = await api.post<Adjustment>('/inventory/adjustments', {
        bodega_id: bodegaId, reason: reason.trim(),
        lines: lines.map((l) => ({
          variant_id: l.variant.id, direction: l.direction, qty: l.qty.trim(),
          unit_cost: l.direction === 'entrada' ? l.unitCost.trim() : null,
        })),
      })
      onSaved(a)
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  const general = err && !/^(bodega_id|reason|lines\[\d+\]\.)/.test(err.code) ? err.message : null

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      {general && <Alert>{general}</Alert>}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-[1fr_2fr]">
        <SelectField label="Bodega" value={bodegaId} onChange={(e) => setBodegaId(e.target.value)} error={fe('bodega_id')}>
          <option value="">Elija una</option>
          {bodegas.map((b) => <option key={b.id} value={b.id}>{b.code} · {b.name}</option>)}
        </SelectField>
        <TextField label="Motivo" value={reason} onChange={(e) => setReason(e.target.value)} error={fe('reason')} maxLength={500} />
      </div>
      {lines.length > 0 && (
        <ol className="m-0 flex list-none flex-col gap-3 p-0">
          {lines.map((l, i) => {
            const n = i + 1
            const f = `lines[${i}]`
            return (
              <li key={l.variant.id + i} className="grid grid-cols-1 items-end gap-3 rounded-md border border-brand-50 p-3 md:grid-cols-[2fr_1fr_1fr_1fr_auto]">
                <p className="m-0 text-sm">
                  <span className="font-mono text-xs">{l.variant.sku}</span> · {l.variant.product_name}
                  {fe(f + '.variant_id') && <span className="block text-xs text-danger">{fe(f + '.variant_id')}</span>}
                </p>
                <SelectField label={`Dirección (línea ${n})`} value={l.direction} onChange={(e) => update(i, { direction: e.target.value as Line['direction'] })}
                  error={fe(f + '.direction')}>
                  <option value="entrada">Entrada</option>
                  <option value="salida">Salida</option>
                </SelectField>
                <TextField label={`Cantidad (línea ${n})`} inputMode="decimal" value={l.qty} onChange={(e) => update(i, { qty: e.target.value })} error={fe(f + '.qty')} />
                {l.direction === 'entrada' ? (
                  <TextField label={`Costo unitario (línea ${n})`} inputMode="decimal" value={l.unitCost} onChange={(e) => update(i, { unitCost: e.target.value })}
                    error={fe(f + '.unit_cost')} />
                ) : <span className="text-xs text-sub">Sale al costo promedio</span>}
                <Button aria-label={`Quitar línea ${n}`} onClick={() => setLines((ls) => ls.filter((_, j) => j !== i))}>Quitar</Button>
              </li>
            )
          })}
        </ol>
      )}
      {fe('lines') && <p className="m-0 text-xs text-danger">{fe('lines')}</p>}
      <VariantPicker stockableOnly onPick={(v) => setLines((ls) => [...ls, { variant: v, direction: 'entrada', qty: '', unitCost: '' }])} />
      <p className="m-0 text-xs text-sub">Cantidades con punto decimal y sin separador de miles, por ejemplo 2.5.</p>
      <div>
        <Button type="submit" variant="primary" disabled={busy || lines.length === 0}>Crear ajuste</Button>
      </div>
    </form>
  )
}
