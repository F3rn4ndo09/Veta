// Shapes of the /api/v1/catalog routes. Money and quantities travel as
// strings ("3190000.00"), never as numbers.

export type ItemType = 'stock' | 'bajo_pedido' | 'servicio' | 'insumo'

export const ITEM_TYPES: [ItemType, string][] = [
  ['stock', 'Stock'],
  ['bajo_pedido', 'Bajo pedido'],
  ['servicio', 'Servicio'],
  ['insumo', 'Insumo'],
]

export const itemTypeLabel = (t: string) => ITEM_TYPES.find(([v]) => v === t)?.[1] ?? t

export interface Category {
  id: string
  code: string
  name: string
  parent_id: string | null
  position: number
  active: boolean
}

export interface ProductSummary {
  id: string
  name: string
  slug: string
  category_id: string
  category_code: string
  category_name: string
  item_type: ItemType
  published: boolean
  active: boolean
  variant_count: number
  skus: string[]
  updated_at: string
}

export interface Variant {
  id: string
  product_id: string
  sku: string
  attributes: Record<string, string>
  position: number
  active: boolean
  shopify_id?: number
}

export interface VariantView extends Variant {
  /** Price in force today, per list code. */
  prices: Record<string, string>
  /** Only present for users with operacion.catalogo.costos. */
  avg_cost?: string
}

export interface Image {
  id: string
  product_id: string
  variant_id: string | null
  file_sha256: string
  position: number
  alt: string
  url: string
}

export interface ProductView {
  id: string
  category_id: string
  category_code: string
  name: string
  slug: string
  description: string
  item_type: ItemType
  unit: string
  lead_time_days: number | null
  tax_rate: string
  materials: string
  dimensions: string
  spaces: string[]
  collections: string[]
  published: boolean
  active: boolean
  created_at: string
  updated_at: string
  variants: VariantView[]
  images: Image[]
}

export interface PriceEntry {
  list: string
  price: string
  valid_from: string
  created_at: string
}

const cop = new Intl.NumberFormat('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })

/** Formats a money string for display; the API value stays a string. */
export function formatCOP(amount: string | undefined | null): string {
  if (amount === undefined || amount === null || amount === '') return '—'
  const n = Number(amount)
  return Number.isFinite(n) ? cop.format(n) : amount
}

/**
 * Normalizes a typed amount to the API's money string: digits with an
 * optional dot and up to two decimals ("3190000" → "3190000.00"). Anything
 * else is sent as typed so the server answers with its 422 for the field.
 */
export function toMoney(typed: string): string {
  const t = typed.trim()
  const m = /^(\d+)(?:\.(\d{1,2}))?$/.exec(t)
  if (!m) return t
  return `${m[1]}.${(m[2] ?? '').padEnd(2, '0')}`
}

export const PERM = {
  ver: 'operacion.catalogo.ver',
  crear: 'operacion.catalogo.crear',
  editar: 'operacion.catalogo.editar',
  precios: 'operacion.catalogo.precios',
  publicar: 'operacion.catalogo.publicar',
  costos: 'operacion.catalogo.costos',
} as const
