import { useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage, type ListResponse } from '../../api'
import { useSession } from '../../auth/session'
import { Alert, Button, Empty, fieldError, TableWrap, TextField } from '../../components/ui'
import { formatCOP, PERM, toMoney, type PriceEntry, type VariantView } from './types'
import { Skeleton } from '../../components/Loaders'

interface Props {
  variant: VariantView
  /** Called after a new price is registered so the parent reloads. */
  onChange: () => void
}

/**
 * Price history of one variant and, with operacion.catalogo.precios, the
 * form for a new price. Prices are never edited: a new row with a later
 * date replaces the current one, so the history is kept as it was.
 */
export function PricesEditor({ variant, onChange }: Props) {
  const { can } = useSession()
  const [items, setItems] = useState<PriceEntry[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [price, setPrice] = useState('')
  const [validFrom, setValidFrom] = useState('')
  const [busy, setBusy] = useState(false)
  const [reload, setReload] = useState(0)

  useEffect(() => {
    let live = true
    api.get<ListResponse<PriceEntry>>(`/catalog/variants/${variant.id}/prices`).then(
      (r) => live && setItems(r.items),
      (e) => live && setError(errorMessage(e)),
    )
    return () => {
      live = false
    }
  }, [variant.id, reload])

  async function submit(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    setBusy(true)
    try {
      await api.put(`/catalog/variants/${variant.id}/prices/PUBLICO`, {
        price: toMoney(price), ...(validFrom ? { valid_from: validFrom } : {}),
      })
      setPrice('')
      setValidFrom('')
      setReload((n) => n + 1)
      onChange()
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  const general = err && err.code !== 'price' && err.code !== 'valid_from' ? err.message : null

  return (
    <div className="flex flex-col gap-3">
      {error && <Alert>{error}</Alert>}
      {items === null ? (
        <Skeleton rows={4} />
      ) : items.length === 0 ? (
        <Empty>Sin precios registrados.</Empty>
      ) : (
        <TableWrap>
          <table className="w-full border-collapse text-left text-sm">
            <caption className="sr-only">Historial de precios de {variant.sku}</caption>
            <thead>
              <tr className="border-b border-brand-50 text-xs text-sub">
                <th className="py-2 pr-4 font-normal">Vigente desde</th>
                <th className="py-2 pr-4 font-normal">Lista</th>
                <th className="py-2 font-normal">Precio</th>
              </tr>
            </thead>
            <tbody>
              {items.map((p) => (
                <tr key={p.list + p.valid_from} className="border-b border-brand-50">
                  <td className="py-2 pr-4 font-mono text-xs">{p.valid_from}</td>
                  <td className="py-2 pr-4">{p.list}</td>
                  <td className="py-2 tabular-nums">{formatCOP(p.price)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </TableWrap>
      )}
      {can(PERM.precios) && (
        <form onSubmit={submit} noValidate className="grid grid-cols-1 items-end gap-3 md:grid-cols-[1fr_1fr_auto]">
          {general && <div className="md:col-span-3"><Alert>{general}</Alert></div>}
          <TextField label="Nuevo precio público (COP)" inputMode="decimal" hint="Sin separador de miles" value={price}
            onChange={(e) => setPrice(e.target.value)} error={fieldError(err, 'price')} />
          <TextField label="Vigente desde" type="date" hint="Vacío: desde hoy" value={validFrom}
            onChange={(e) => setValidFrom(e.target.value)} error={fieldError(err, 'valid_from')} />
          <Button type="submit" variant="primary" disabled={busy || price.trim() === ''}>Registrar precio</Button>
        </form>
      )}
    </div>
  )
}
