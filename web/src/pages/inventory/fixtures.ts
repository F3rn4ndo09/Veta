import type { Adjustment, Bodega, Transfer } from './types'

export const bodegas: Bodega[] = [
  { id: 'b-baq', code: 'BAQ-PPAL', name: 'Principal Barranquilla', sede_id: 's-baq', sede_code: 'BAQ', active: true },
  { id: 'b-bog', code: 'BOG-PPAL', name: 'Principal Bogotá', sede_id: 's-bog', sede_code: 'BOG', active: true },
]

export function adjustment(over: Partial<Adjustment> = {}): Adjustment {
  return {
    id: 'a1', number: 7, bodega_id: 'b-baq', bodega_code: 'BAQ-PPAL', sede_id: 's-baq', reason: 'Conteo físico',
    status: 'borrador', created_by: 'u2', created_at: '2026-12-20T15:00:00Z', decided_by: null, decided_at: null, decision_note: '',
    lines: [{ line_no: 1, variant_id: 'v1', sku: 'SX-MES-0001-01', product_name: 'Mesa Roble', direction: 'entrada', qty: '2.000', unit_cost: '250000.0000' }],
    ...over,
  }
}

export function transfer(over: Partial<Transfer> = {}): Transfer {
  return {
    id: 't1', number: 3, from_bodega_id: 'b-bog', from_code: 'BOG-PPAL', from_sede_id: 's-bog',
    to_bodega_id: 'b-baq', to_code: 'BAQ-PPAL', to_sede_id: 's-baq', status: 'despachado', note: '',
    dispatched_by: 'u2', dispatched_at: '2026-12-20T15:00:00Z', received_by: null, received_at: null, cancelled_by: null, cancelled_at: null,
    lines: [{ line_no: 1, variant_id: 'v1', sku: 'SX-MES-0001-01', product_name: 'Mesa Roble', qty: '1.000' }],
    ...over,
  }
}
