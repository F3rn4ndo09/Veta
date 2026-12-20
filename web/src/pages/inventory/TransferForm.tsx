import { useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../../api'
import { Alert, Button, fieldError, SelectField, TextField } from '../../components/ui'
import type { Bodega, Transfer, VariantHit } from './types'
import { VariantPicker } from './VariantPicker'

interface Line {
  variant: VariantHit
  qty: string
}

interface Props {
  /** Origin choices: bodegas of the user's sedes. */
  origins: Bodega[]
  /** Destination choices: every active bodega. */
  destinations: Bodega[]
  onSaved: (t: Transfer) => void
}

/** Dispatches a transfer: stock leaves the origin now and stays in transit until the destination receives it. */
export function TransferForm({ origins, destinations, onSaved }: Props) {
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [note, setNote] = useState('')
  const [lines, setLines] = useState<Line[]>([])
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const fe = (f: string) => fieldError(err, f)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    setBusy(true)
    try {
      const t = await api.post<Transfer>('/inventory/transfers', {
        from_bodega_id: from, to_bodega_id: to, note: note.trim(),
        lines: lines.map((l) => ({ variant_id: l.variant.id, qty: l.qty.trim() })),
      })
      onSaved(t)
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  const general = err && !/^(bodega_id|from_bodega_id|to_bodega_id|note|lines\[\d+\]\.)/.test(err.code) ? err.message : null

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      {general && <Alert>{general}</Alert>}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
        <SelectField label="Bodega de origen" value={from} onChange={(e) => setFrom(e.target.value)} error={fe('from_bodega_id') ?? fe('bodega_id')}>
          <option value="">Elija una</option>
          {origins.map((b) => <option key={b.id} value={b.id}>{b.code} · {b.name}</option>)}
        </SelectField>
        <SelectField label="Bodega de destino" value={to} onChange={(e) => setTo(e.target.value)} error={fe('to_bodega_id')}>
          <option value="">Elija una</option>
          {destinations.filter((b) => b.id !== from).map((b) => <option key={b.id} value={b.id}>{b.code} · {b.name}</option>)}
        </SelectField>
        <TextField label="Nota" value={note} onChange={(e) => setNote(e.target.value)} error={fe('note')} maxLength={500} />
      </div>
      {lines.length > 0 && (
        <ol className="m-0 flex list-none flex-col gap-3 p-0">
          {lines.map((l, i) => (
            <li key={l.variant.id + i} className="grid grid-cols-1 items-end gap-3 rounded-md border border-brand-50 p-3 md:grid-cols-[2fr_1fr_auto]">
              <p className="m-0 text-sm">
                <span className="font-mono text-xs">{l.variant.sku}</span> · {l.variant.product_name}
                {fe(`lines[${i}].variant_id`) && <span className="block text-xs text-danger">{fe(`lines[${i}].variant_id`)}</span>}
              </p>
              <TextField label={`Cantidad (línea ${i + 1})`} inputMode="decimal" value={l.qty}
                onChange={(e) => setLines((ls) => ls.map((x, j) => (j === i ? { ...x, qty: e.target.value } : x)))} error={fe(`lines[${i}].qty`)} />
              <Button aria-label={`Quitar línea ${i + 1}`} onClick={() => setLines((ls) => ls.filter((_, j) => j !== i))}>Quitar</Button>
            </li>
          ))}
        </ol>
      )}
      {fe('lines') && <p className="m-0 text-xs text-danger">{fe('lines')}</p>}
      <VariantPicker stockableOnly onPick={(v) => setLines((ls) => [...ls, { variant: v, qty: '' }])} />
      <div>
        <Button type="submit" variant="primary" disabled={busy || lines.length === 0}>Despachar traslado</Button>
      </div>
    </form>
  )
}
