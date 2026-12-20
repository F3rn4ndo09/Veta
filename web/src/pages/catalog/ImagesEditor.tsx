import { useRef, useState, type DragEvent, type FormEvent } from 'react'
import { api, errorMessage } from '../../api'
import { Alert, Button, SelectField, TextField } from '../../components/ui'
import type { Image, Variant } from './types'

interface Props {
  productId: string
  images: Image[]
  /** Variants the new image may be tied to; omitted, images are for the whole product. */
  variants?: Variant[]
  /** Called after any change so the parent reloads the product. */
  onChange: () => void
  readOnly?: boolean
}

const ALT_REQUIRED = 'Escriba el texto alternativo: describe la imagen para quien no la ve.'

/**
 * Lists a product's images in their order. The order changes by dragging
 * or, for keyboard and touch users, with the up/down buttons; each change is
 * sent at once as the full list of ids. Uploading takes the file to /files
 * and then ties it to the product, with an alt text that is required here
 * (the API accepts it empty; the web never shows an image without one).
 */
export function ImagesEditor({ productId, images, variants = [], onChange, readOnly = false }: Props) {
  const [order, setOrder] = useState(() => [...images].sort((a, b) => a.position - b.position))
  const [seen, setSeen] = useState(images)
  const [error, setError] = useState<string | null>(null)
  const [altError, setAltError] = useState<string | undefined>()
  const [busy, setBusy] = useState(false)
  const [alt, setAlt] = useState('')
  const [variantId, setVariantId] = useState('')
  const [file, setFile] = useState<File | null>(null)
  // Bumped to remount (and so clear) the file input after an upload.
  const [fileKey, setFileKey] = useState(0)
  const dragFrom = useRef<number | null>(null)

  // A new images prop (after the parent reloads) replaces the local order.
  if (images !== seen) {
    setSeen(images)
    setOrder([...images].sort((a, b) => a.position - b.position))
  }

  async function reorder(from: number, to: number) {
    if (from === to || to < 0 || to >= order.length) return
    const prev = order
    const next = [...order]
    const [moved] = next.splice(from, 1)
    next.splice(to, 0, moved)
    setOrder(next)
    setError(null)
    try {
      await api.put(`/catalog/products/${productId}/images/order`, next.map((i) => i.id))
      onChange()
    } catch (e) {
      setOrder(prev)
      setError(errorMessage(e))
    }
  }

  async function remove(img: Image) {
    if (!window.confirm('¿Quitar esta imagen del producto?')) return
    setError(null)
    try {
      await api.del(`/catalog/images/${img.id}`)
      onChange()
    } catch (e) {
      setError(errorMessage(e))
    }
  }

  async function upload(e: FormEvent) {
    e.preventDefault()
    setError(null)
    setAltError(undefined)
    if (!file) {
      setError('Elija el archivo de la imagen.')
      return
    }
    if (alt.trim() === '') {
      setAltError(ALT_REQUIRED)
      return
    }
    setBusy(true)
    try {
      const stored = await api.upload<{ sha256: string }>('/files', file)
      await api.post(`/catalog/products/${productId}/images`, {
        file_sha256: stored.sha256, alt: alt.trim(), variant_id: variantId || null,
      })
      setAlt('')
      setVariantId('')
      setFile(null)
      setFileKey((k) => k + 1)
      onChange()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const onDrop = (to: number) => (e: DragEvent) => {
    e.preventDefault()
    const from = dragFrom.current
    dragFrom.current = null
    if (from !== null) void reorder(from, to)
  }

  return (
    <div className="flex flex-col gap-4">
      {error && <Alert>{error}</Alert>}
      {order.length === 0 ? (
        <p className="m-0 text-sm text-sub">El producto aún no tiene imágenes.</p>
      ) : (
        <ol className="m-0 grid list-none grid-cols-1 gap-3 p-0 sm:grid-cols-2 lg:grid-cols-3">
          {order.map((img, i) => (
            <li
              key={img.id}
              draggable={!readOnly}
              onDragStart={() => (dragFrom.current = i)}
              onDragOver={(e) => e.preventDefault()}
              onDrop={onDrop(i)}
              className="flex flex-col gap-2 rounded-md border border-brand-50 bg-white p-3"
            >
              <img src={img.url} alt={img.alt} className="aspect-square w-full rounded object-cover" loading="lazy" />
              <p className="m-0 text-xs text-sub">{i + 1}. {img.alt || 'Sin texto alternativo'}</p>
              {img.variant_id && (
                <p className="m-0 text-xs text-sub">Variante {variants.find((v) => v.id === img.variant_id)?.sku ?? ''}</p>
              )}
              {!readOnly && (
                <div className="flex flex-wrap gap-2">
                  <Button aria-label={`Subir imagen ${i + 1}`} disabled={i === 0} onClick={() => reorder(i, i - 1)}>↑</Button>
                  <Button aria-label={`Bajar imagen ${i + 1}`} disabled={i === order.length - 1} onClick={() => reorder(i, i + 1)}>↓</Button>
                  <Button variant="danger" onClick={() => remove(img)}>Quitar</Button>
                </div>
              )}
            </li>
          ))}
        </ol>
      )}
      {!readOnly && (
        <form onSubmit={upload} noValidate className="grid grid-cols-1 items-end gap-4 md:grid-cols-[1fr_1fr_1fr_auto]">
          <TextField label="Archivo de imagen" type="file" accept="image/jpeg,image/png,image/webp" key={fileKey}
            onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
          <TextField label="Texto alternativo" value={alt} onChange={(e) => setAlt(e.target.value)} maxLength={200} error={altError} />
          {variants.length > 1 ? (
            <SelectField label="Variante" value={variantId} onChange={(e) => setVariantId(e.target.value)}>
              <option value="">Todo el producto</option>
              {variants.map((v) => <option key={v.id} value={v.id}>{v.sku}</option>)}
            </SelectField>
          ) : <span />}
          <Button type="submit" variant="primary" disabled={busy}>Cargar imagen</Button>
        </form>
      )}
    </div>
  )
}
