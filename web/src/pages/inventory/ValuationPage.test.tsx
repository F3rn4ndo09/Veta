import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import { mockFetch, renderWithSession } from '../../testing'
import { ValuationPage } from './ValuationPage'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ValuationPage', () => {
  it('shows the totals by bodega and category', async () => {
    mockFetch({
      'GET /api/v1/inventory/valuation': {
        at: '2026-12-20', on_hand_value: '1000000.00', in_transit_value: '0.00', total: '1000000.00',
        by_bodega: [{ code: 'BAQ-PPAL', name: 'Principal Barranquilla', on_hand_value: '1000000.00', in_transit_value: '0.00', total: '1000000.00' }],
        by_category: [{ code: 'MES', name: 'Mesas', on_hand_value: '1000000.00', in_transit_value: '0.00', total: '1000000.00' }],
      },
    }, ['operacion.inventario.ver', 'operacion.catalogo.costos'])
    renderWithSession(<ValuationPage />)
    expect(await screen.findByText('Principal Barranquilla')).toBeInTheDocument()
    expect(screen.getByText('Mesas')).toBeInTheDocument()
  })
})
