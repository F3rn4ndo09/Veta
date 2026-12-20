import type { Category, ProductSummary, ProductView } from './types'

export const categories: Category[] = [
  { id: 'c-sof', code: 'SOF', name: 'Sofás', parent_id: null, position: 2, active: true },
  { id: 'c-cam', code: 'CAM', name: 'Camas', parent_id: null, position: 10, active: true },
]

export const summary: ProductSummary = {
  id: 'p1', name: 'Sofá Flavio', slug: 'sofa-flavio', category_id: 'c-sof', category_code: 'SOF', category_name: 'Sofás',
  item_type: 'bajo_pedido', published: true, active: true, variant_count: 1, skus: ['SX-SOF-0001-01'], updated_at: '2026-12-20T12:00:00Z',
}

export function productView(over: Partial<ProductView> = {}): ProductView {
  return {
    id: 'p1', category_id: 'c-sof', category_code: 'SOF', name: 'Sofá Flavio', slug: 'sofa-flavio', description: '',
    item_type: 'bajo_pedido', unit: 'und', lead_time_days: 30, tax_rate: '19', materials: '', dimensions: '',
    spaces: ['Sala'], collections: [], published: false, active: true, created_at: '', updated_at: '',
    variants: [{ id: 'v1', product_id: 'p1', sku: 'SX-SOF-0001-01', attributes: { Medidas: '200 cm' }, position: 1, active: true, prices: { PUBLICO: '3190000.00' } }],
    images: [],
    ...over,
  }
}
