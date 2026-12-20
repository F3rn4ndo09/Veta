// Shapes of the /api/v1/inventory and /api/v1/bodegas routes. Quantities
// and money travel as strings ("2.500", "250000.0000"), never as numbers.
import { useEffect, useState } from 'react'
import { api, errorMessage, type ListResponse, type Me } from '../../api'
import { useSession } from '../../auth/session'

export interface Bodega {
  id: string
  code: string
  name: string
  sede_id: string
  sede_code: string
  active: boolean
}

export interface StockRow {
  bodega_id: string
  bodega_code: string
  variant_id: string
  sku: string
  product_name: string
  on_hand: string
  in_transit: string
  avg_cost?: string
  value?: string
}

export interface AdjustmentLine {
  line_no: number
  variant_id: string
  sku: string
  product_name: string
  direction: 'entrada' | 'salida'
  qty: string
  unit_cost: string | null
}

export interface Adjustment {
  id: string
  number: number
  bodega_id: string
  bodega_code: string
  sede_id: string
  reason: string
  status: 'borrador' | 'aprobado' | 'rechazado'
  created_by: string
  created_at: string
  decided_by: string | null
  decided_at: string | null
  decision_note: string
  lines: AdjustmentLine[]
}

export interface TransferLine {
  line_no: number
  variant_id: string
  sku: string
  product_name: string
  qty: string
}

export interface Transfer {
  id: string
  number: number
  from_bodega_id: string
  from_code: string
  from_sede_id: string
  to_bodega_id: string
  to_code: string
  to_sede_id: string
  status: 'despachado' | 'recibido' | 'anulado'
  note: string
  dispatched_by: string
  dispatched_at: string
  received_by: string | null
  received_at: string | null
  cancelled_by: string | null
  cancelled_at: string | null
  lines: TransferLine[]
}

export interface KardexRow {
  at: string
  kind: string
  bodega_code: string
  qty: string
  balance: string
  unit_cost?: string
  ref_type: string
  ref_id: string | null
}

export interface Kardex {
  opening: string
  closing: string
  rows: KardexRow[]
}

export interface ValuationLine {
  id?: string
  code: string
  name?: string
  on_hand_value: string
  in_transit_value: string
  total: string
}

export interface Valuation {
  at: string
  by_bodega: ValuationLine[]
  by_category: ValuationLine[]
  on_hand_value: string
  in_transit_value: string
  total: string
}

/** A result of GET /catalog/variants?q=. */
export interface VariantHit {
  id: string
  sku: string
  product_id: string
  product_name: string
  item_type: string
  active: boolean
}

export const PERM = {
  ver: 'operacion.inventario.ver',
  ajustar: 'operacion.inventario.ajustar',
  aprobar: 'operacion.inventario.aprobar',
  trasladar: 'operacion.inventario.trasladar',
  costos: 'operacion.catalogo.costos',
} as const

export const KIND_LABELS: Record<string, string> = {
  saldo_inicial: 'Saldo inicial',
  ajuste_entrada: 'Ajuste (entrada)',
  ajuste_salida: 'Ajuste (salida)',
  traslado_salida: 'Traslado (salida)',
  traslado_entrada: 'Traslado (entrada)',
}

export const ADJUSTMENT_STATUS: Record<string, string> = { borrador: 'Por aprobar', aprobado: 'Aprobado', rechazado: 'Rechazado' }
export const TRANSFER_STATUS: Record<string, string> = { despachado: 'En tránsito', recibido: 'Recibido', anulado: 'Anulado' }

const qtyFormat = new Intl.NumberFormat('es-CO', { maximumFractionDigits: 3 })

/** Formats a quantity string for display ("2.500" → "2,5"). */
export function formatQty(q: string | undefined | null): string {
  if (q === undefined || q === null || q === '') return '—'
  const n = Number(q)
  return Number.isFinite(n) ? qtyFormat.format(n) : q
}

const dateTime = new Intl.DateTimeFormat('es-CO', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'America/Bogota' })

export function formatDateTime(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : dateTime.format(d)
}

/** Whether the signed-in user belongs to sede (any role there). */
export function inMySedes(me: Me | null | undefined, sedeId: string): boolean {
  return !!me && (me.all_sedes || me.sedes.includes(sedeId))
}

/**
 * Active bodegas: all of them, and those of the user's sedes. The server
 * still checks the sede of every bodega a request touches; this only keeps
 * the screens from offering bodegas the user cannot use.
 */
export function useBodegas(): { all: Bodega[]; mine: Bodega[]; error: string | null; loaded: boolean } {
  const { me } = useSession()
  const [all, setAll] = useState<Bodega[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => {
    api.get<ListResponse<Bodega>>('/bodegas').then((r) => setAll(r.items.filter((b) => b.active)), (e) => setError(errorMessage(e)))
  }, [])
  const list = all ?? []
  return { all: list, mine: list.filter((b) => inMySedes(me, b.sede_id)), error, loaded: all !== null }
}
