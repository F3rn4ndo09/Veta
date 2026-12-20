import { useCallback, useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api, errorMessage, type ListResponse } from '../../api'
import { useSession } from '../../auth/session'
import { Alert, Badge, Card, PageHeader } from '../../components/ui'
import { ImagesEditor } from './ImagesEditor'
import { PricesEditor } from './PricesEditor'
import { ProductForm } from './ProductForm'
import { itemTypeLabel, PERM, type Category, type ProductView } from './types'
import { VariantsEditor } from './VariantsEditor'

const back = <Link to="/catalogo" className="text-sm text-brand-700 underline-offset-2 hover:underline">Volver al catálogo</Link>

/** /catalogo/nuevo (no :id) creates a product; /catalogo/:id shows and edits one. */
export function ProductPage() {
  const { id } = useParams()
  const navigate = useNavigate()
  const { can } = useSession()
  const [categories, setCategories] = useState<Category[] | null>(null)
  const [product, setProduct] = useState<ProductView | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api.get<ListResponse<Category>>('/catalog/categories?include_inactive=true').then((r) => setCategories(r.items), (e) => setError(errorMessage(e)))
  }, [])

  const load = useCallback(() => {
    if (!id) return
    api.get<ProductView>(`/catalog/products/${id}`).then(setProduct, (e) => setError(errorMessage(e)))
  }, [id])
  useEffect(load, [load])

  if (!id) {
    if (!can(PERM.crear)) return <Alert>No tiene permiso para crear productos.</Alert>
    return (
      <div className="flex flex-col gap-6">
        <PageHeader eyebrow="Catálogo" title="Nuevo producto">{back}</PageHeader>
        {error && <Alert>{error}</Alert>}
        <Card>
          {categories === null ? <p role="status" className="m-0 text-sm text-sub">Cargando…</p> : (
            <ProductForm categories={categories} onSaved={(p) => navigate(`/catalogo/${p.id}`, { replace: true })} />
          )}
        </Card>
      </div>
    )
  }

  if (product === null || categories === null) {
    return error ? <Alert>{error}</Alert> : <p role="status" className="m-0 p-10 text-sm text-sub">Cargando…</p>
  }

  const editable = can(PERM.editar)
  const category = categories.find((c) => c.id === product.category_id)

  return (
    <div className="flex flex-col gap-6">
      <PageHeader eyebrow={`Catálogo · ${category?.name ?? product.category_code}`} title={product.name}>{back}</PageHeader>
      {error && <Alert>{error}</Alert>}
      <div className="flex flex-wrap gap-2">
        <Badge>{itemTypeLabel(product.item_type)}</Badge>
        {product.published && <Badge tone="strong">Publicado</Badge>}
        {!product.active && <Badge>Inactivo</Badge>}
      </div>
      <Card title="Datos del producto">
        {editable ? (
          <ProductForm key={product.updated_at} product={product} categories={categories} onSaved={setProduct} />
        ) : (
          <dl className="m-0 grid grid-cols-1 gap-x-6 gap-y-3 text-sm md:grid-cols-2">
            <div><dt className="text-xs text-sub">Unidad</dt><dd className="m-0">{product.unit}</dd></div>
            <div><dt className="text-xs text-sub">Plazo de entrega</dt><dd className="m-0">{product.lead_time_days ?? '—'} días</dd></div>
            <div><dt className="text-xs text-sub">IVA</dt><dd className="m-0">{product.tax_rate} %</dd></div>
            <div><dt className="text-xs text-sub">Materiales</dt><dd className="m-0">{product.materials || '—'}</dd></div>
            <div><dt className="text-xs text-sub">Dimensiones</dt><dd className="m-0">{product.dimensions || '—'}</dd></div>
            <div><dt className="text-xs text-sub">Espacios</dt><dd className="m-0">{product.spaces.join(', ') || '—'}</dd></div>
            <div className="md:col-span-2"><dt className="text-xs text-sub">Descripción</dt><dd className="m-0 whitespace-pre-line">{product.description || '—'}</dd></div>
          </dl>
        )}
      </Card>
      <Card title="Variantes">
        <VariantsEditor product={product} onChange={load} />
      </Card>
      <Card title="Precios">
        <div className="flex flex-col gap-6">
          {product.variants.map((v) => (
            <section key={v.id} className="flex flex-col gap-2">
              <h3 className="m-0 font-mono text-sm">{v.sku}</h3>
              <PricesEditor variant={v} onChange={load} />
            </section>
          ))}
        </div>
      </Card>
      <Card title="Imágenes">
        <ImagesEditor productId={product.id} images={product.images} variants={product.variants} onChange={load} readOnly={!editable} />
      </Card>
    </div>
  )
}
