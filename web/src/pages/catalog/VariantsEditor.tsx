import { useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../../api'
import { useSession } from '../../auth/session'
import { Alert, Badge, Button, fieldError, TableWrap, TextField } from '../../components/ui'
import { formatCOP, PERM, type ProductView, type VariantView } from './types'

interface Props {
  product: ProductView
  /** Called after any change so the parent reloads the product. */
  onChange: () => void
}

/** "Medidas: 240 cm" lines to an attributes map; lines without ":" are ignored. */
export function parseAttributes(text: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of text.split('\n')) {
    const i = line.indexOf(':')
    if (i <= 0) continue
    const k = line.slice(0, i).trim()
    const v = line.slice(i + 1).trim()
    if (k && v) out[k] = v
  }
  return out
}

const formatAttributes = (a: Record<string, string>) => Object.entries(a).map(([k, v]) => `${k}: ${v}`).join(' · ')

const textArea =
  'min-h-20 w-full rounded-md border border-brand-50 bg-white px-3.5 py-2 text-sm text-ink focus:border-brand aria-[invalid=true]:border-danger'

/**
 * Variants of a product with their SKU, attributes, price in force and,
 * with operacion.catalogo.costos, the average cost. A new variant's SKU is
 * assigned by the server when left empty.
 */
export function VariantsEditor({ product, onChange }: Props) {
  const { can } = useSession()
  const editable = can(PERM.editar)
  const showCost = can(PERM.costos)
  const [sku, setSku] = useState('')
  const [attrs, setAttrs] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)

  async function add(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    setBusy(true)
    try {
      await api.post(`/catalog/products/${product.id}/variants`, { sku: sku.trim().toUpperCase(), attributes: parseAttributes(attrs), active: true })
      setSku('')
      setAttrs('')
      onChange()
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  async function toggle(v: VariantView) {
    setErr(null)
    try {
      await api.patch(`/catalog/variants/${v.id}`, { active: !v.active })
      onChange()
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    }
  }

  const general = err && err.code !== 'sku' && err.code !== 'attributes' ? err.message : null

  return (
    <div className="flex flex-col gap-4">
      {general && <Alert>{general}</Alert>}
      <TableWrap>
        <table className="w-full border-collapse text-left text-sm">
          <thead>
            <tr className="border-b border-brand-50 text-xs text-sub">
              <th className="py-2 pr-4 font-normal">SKU</th>
              <th className="py-2 pr-4 font-normal">Atributos</th>
              <th className="py-2 pr-4 font-normal">Precio público</th>
              {showCost && <th className="py-2 pr-4 font-normal">Costo promedio</th>}
              <th className="py-2 font-normal">Estado</th>
            </tr>
          </thead>
          <tbody>
            {product.variants.map((v) => (
              <tr key={v.id} className="border-b border-brand-50 align-top">
                <td className="py-3 pr-4 font-mono text-xs">{v.sku}</td>
                <td className="py-3 pr-4">{formatAttributes(v.attributes) || '—'}</td>
                <td className="py-3 pr-4 tabular-nums">{formatCOP(v.prices.PUBLICO)}</td>
                {showCost && <td className="py-3 pr-4 tabular-nums">{formatCOP(v.avg_cost)}</td>}
                <td className="py-3">
                  <div className="flex flex-wrap items-center gap-2">
                    {v.active ? <Badge tone="soft">Activa</Badge> : <Badge>Inactiva</Badge>}
                    {editable && (
                      <Button onClick={() => toggle(v)}>{v.active ? `Desactivar ${v.sku}` : `Activar ${v.sku}`}</Button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </TableWrap>
      {editable && (
        <form onSubmit={add} noValidate className="grid grid-cols-1 items-end gap-3 md:grid-cols-[1fr_2fr_auto]">
          <TextField label="SKU (opcional)" hint="Vacío: se asigna el siguiente" value={sku} onChange={(e) => setSku(e.target.value)}
            error={fieldError(err, 'sku')} autoComplete="off" />
          <div className="flex flex-col gap-1">
            <label htmlFor="variant-attrs" className="text-xs text-sub">Atributos de la nueva variante</label>
            <textarea id="variant-attrs" className={textArea} value={attrs} onChange={(e) => setAttrs(e.target.value)}
              placeholder={'Medidas: 240 cm\nColor: Arena'} aria-describedby="variant-attrs-msg"
              aria-invalid={fieldError(err, 'attributes') ? true : undefined} />
            <span id="variant-attrs-msg" className={fieldError(err, 'attributes') ? 'text-xs text-danger' : 'text-xs text-sub'}>
              {fieldError(err, 'attributes') ?? 'Una línea por atributo, «Nombre: valor».'}
            </span>
          </div>
          <Button type="submit" variant="primary" disabled={busy}>Agregar variante</Button>
        </form>
      )}
    </div>
  )
}
