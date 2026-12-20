import { useEffect, useState } from 'react'
import { api, errorMessage, type ListResponse } from '../../api'
import { Button, TextField } from '../../components/ui'
import type { VariantHit } from './types'

interface Props {
  onPick: (v: VariantHit) => void
  /** Verb of the result buttons: "Agregar" in forms, "Elegir" in filters. */
  verb?: string
  /** Keep only results that carry stock (stock and insumo). */
  stockableOnly?: boolean
}

/** Searches variants by SKU or product name (300 ms debounce) and offers each result as a button. */
export function VariantPicker({ onPick, verb = 'Agregar', stockableOnly = false }: Props) {
  const [q, setQ] = useState('')
  const [hits, setHits] = useState<VariantHit[]>([])
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const term = q.trim()
    if (term.length < 2) {
      setHits([])
      return
    }
    let live = true
    const t = setTimeout(() => {
      api.get<ListResponse<VariantHit>>('/catalog/variants?q=' + encodeURIComponent(term)).then(
        (r) => live && setHits(r.items.filter((v) => !stockableOnly || v.item_type === 'stock' || v.item_type === 'insumo')),
        (e) => live && setError(errorMessage(e)),
      )
    }, 300)
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [q, stockableOnly])

  return (
    <div className="flex flex-col gap-2">
      <TextField label="Buscar producto por SKU o nombre" type="search" value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off"
        error={error ?? undefined} hint={stockableOnly ? 'Solo productos que llevan existencias (stock o insumo).' : undefined} />
      {hits.length > 0 && (
        <ul className="m-0 flex list-none flex-col gap-1 p-0">
          {hits.map((v) => (
            <li key={v.id}>
              <Button
                aria-label={`${verb} ${v.sku} ${v.product_name}`}
                className="w-full justify-start text-left"
                onClick={() => {
                  onPick(v)
                  setQ('')
                  setHits([])
                }}
              >
                <span className="font-mono text-xs">{v.sku}</span>
                <span>{v.product_name}</span>
                {!v.active && <span className="text-xs text-sub">(inactiva)</span>}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {q.trim().length >= 2 && hits.length === 0 && !error && <p className="m-0 text-xs text-sub">Sin resultados por ahora.</p>}
    </div>
  )
}
