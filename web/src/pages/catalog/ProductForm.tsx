import { useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../../api'
import { useSession } from '../../auth/session'
import { Alert, Button, Checkbox, fieldError, SelectField, TextField } from '../../components/ui'
import { ITEM_TYPES, PERM, toMoney, type Category, type ItemType, type ProductView } from './types'

interface Props {
  /** The product to edit; absent to create one. */
  product?: ProductView
  categories: Category[]
  /** Called with the saved product, as the API now returns it. */
  onSaved: (p: ProductView) => void
}

const tags = (s: string) => s.split(',').map((t) => t.trim()).filter(Boolean)

const textArea =
  'min-h-24 w-full rounded-md border border-brand-50 bg-white px-3.5 py-2 text-sm text-ink focus:border-brand aria-[invalid=true]:border-danger'

/**
 * Creates or edits a product's own fields. On create it also sets the
 * first variant's PUBLICO price, which the API takes in a second call: a
 * failure there leaves the product created and shows the error on the price
 * field, so the user can fix it and save again (only the price is retried).
 */
export function ProductForm({ product, categories, onSaved }: Props) {
  const { can } = useSession()
  const editing = product !== undefined
  const [name, setName] = useState(product?.name ?? '')
  const [categoryId, setCategoryId] = useState(product?.category_id ?? '')
  const [itemType, setItemType] = useState<ItemType>(product?.item_type ?? 'stock')
  const [unit, setUnit] = useState(product?.unit ?? 'und')
  const [leadTime, setLeadTime] = useState(product?.lead_time_days?.toString() ?? '')
  const [taxRate, setTaxRate] = useState(product?.tax_rate ?? '19')
  const [description, setDescription] = useState(product?.description ?? '')
  const [materials, setMaterials] = useState(product?.materials ?? '')
  const [dimensions, setDimensions] = useState(product?.dimensions ?? '')
  const [spaces, setSpaces] = useState((product?.spaces ?? []).join(', '))
  const [collections, setCollections] = useState((product?.collections ?? []).join(', '))
  const [published, setPublished] = useState(product?.published ?? false)
  const [active, setActive] = useState(product?.active ?? true)
  const [price, setPrice] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  // Set once the product exists but its price call failed.
  const [created, setCreated] = useState<ProductView | null>(null)
  const fe = (f: string) => fieldError(err, f)
  const withPrice = !editing && can(PERM.precios)

  async function setFirstPrice(p: ProductView) {
    const v = p.variants[0]
    if (!withPrice || !v || price.trim() === '') return
    await api.put(`/catalog/variants/${v.id}/prices/PUBLICO`, { price: toMoney(price) })
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    if (!editing && categoryId === '') {
      setErr(new ApiError(422, 'category_id', 'Elija la categoría'))
      return
    }
    const leadText = leadTime.trim()
    if (leadText !== '' && !/^\d{1,4}$/.test(leadText)) {
      setErr(new ApiError(422, 'lead_time_days', 'Escriba los días como número entero, o déjelo vacío'))
      return
    }
    const lead = leadText === '' ? null : Number(leadText)
    const fields = {
      name, category_id: categoryId, item_type: itemType, unit, lead_time_days: lead, tax_rate: taxRate.trim(),
      description, materials, dimensions, spaces: tags(spaces), collections: tags(collections),
      ...(can(PERM.publicar) ? { published } : {}),
    }
    setBusy(true)
    try {
      let saved: ProductView
      if (editing) {
        saved = await api.patch<ProductView>(`/catalog/products/${product.id}`, { ...fields, active })
      } else {
        const p = created ?? (await api.post<ProductView>('/catalog/products', {
          ...fields, published: can(PERM.publicar) && published, variants: [{ sku: '', attributes: {}, active: true }],
        }))
        setCreated(p)
        await setFirstPrice(p)
        saved = await api.get<ProductView>(`/catalog/products/${p.id}`)
      }
      onSaved(saved)
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  const known = ['name', 'category_id', 'item_type', 'unit', 'lead_time_days', 'tax_rate', 'description', 'materials', 'dimensions', 'spaces', 'collections', 'price', 'slug']
  const general = err && !known.includes(err.code) ? err.message : null

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      {created && <Alert tone="info">El producto quedó creado. Corrija el precio y guarde de nuevo.</Alert>}
      {general && <Alert>{general}</Alert>}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <TextField label="Nombre" value={name} onChange={(e) => setName(e.target.value)} error={fe('name') ?? fe('slug')} required maxLength={200} />
        <SelectField label="Categoría" value={categoryId} onChange={(e) => setCategoryId(e.target.value)} error={fe('category_id')} disabled={created !== null}
          hint={editing ? 'Cambiar la categoría no cambia los SKU ya asignados.' : undefined}>
          <option value="">Elija una</option>
          {categories.filter((c) => c.active || c.id === categoryId).map((c) => <option key={c.id} value={c.id}>{c.name} ({c.code})</option>)}
        </SelectField>
        <SelectField label="Tipo" value={itemType} onChange={(e) => setItemType(e.target.value as ItemType)} error={fe('item_type')}>
          {ITEM_TYPES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
        </SelectField>
        <TextField label="Unidad" value={unit} onChange={(e) => setUnit(e.target.value)} error={fe('unit')} maxLength={10} />
        <TextField label="Plazo de entrega (días)" inputMode="numeric" value={leadTime} onChange={(e) => setLeadTime(e.target.value)} error={fe('lead_time_days')} />
        <TextField label="IVA (%)" inputMode="decimal" value={taxRate} onChange={(e) => setTaxRate(e.target.value)} error={fe('tax_rate')} />
        <TextField label="Materiales" value={materials} onChange={(e) => setMaterials(e.target.value)} error={fe('materials')} />
        <TextField label="Dimensiones" value={dimensions} onChange={(e) => setDimensions(e.target.value)} error={fe('dimensions')} />
        <TextField label="Espacios" hint="Separados por coma: Sala, Comedor…" value={spaces} onChange={(e) => setSpaces(e.target.value)} error={fe('spaces')} />
        <TextField label="Colecciones" hint="Separadas por coma." value={collections} onChange={(e) => setCollections(e.target.value)} error={fe('collections')} />
        {withPrice && (
          <TextField label="Precio público (COP)" inputMode="decimal" hint="Sin separador de miles, ej. 3190000" value={price}
            onChange={(e) => setPrice(e.target.value)} error={fe('price')} />
        )}
      </div>
      <div className="flex flex-col gap-1">
        <label htmlFor="product-description" className="text-xs text-sub">Descripción</label>
        <textarea id="product-description" className={textArea} value={description} onChange={(e) => setDescription(e.target.value)}
          maxLength={5000} aria-invalid={fe('description') ? true : undefined} aria-describedby={fe('description') ? 'product-description-msg' : undefined} />
        {fe('description') && <span id="product-description-msg" className="text-xs text-danger">{fe('description')}</span>}
      </div>
      <div className="flex flex-wrap gap-6">
        {can(PERM.publicar) && <Checkbox label="Publicado en la web" checked={published} onChange={(e) => setPublished(e.target.checked)} />}
        {editing && <Checkbox label="Activo" checked={active} onChange={(e) => setActive(e.target.checked)} />}
      </div>
      <div>
        <Button type="submit" variant="primary" disabled={busy}>{editing ? 'Guardar cambios' : 'Crear producto'}</Button>
      </div>
    </form>
  )
}
