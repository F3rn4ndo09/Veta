import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { calls, mockFetch, renderWithSession } from '../../testing'
import { KardexPage } from './KardexPage'
import { bodegas } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('KardexPage', () => {
  it('loads the kardex of the picked variant and links the CSV with the same filters', async () => {
    const fetch = mockFetch({
      'GET /api/v1/bodegas': { items: bodegas },
      'GET /api/v1/catalog/variants': { items: [{ id: 'v1', sku: 'SX-MES-0001-01', product_id: 'p1', product_name: 'Mesa Roble', item_type: 'stock', active: true }] },
      'GET /api/v1/inventory/kardex': { opening: '0.000', closing: '4.000', rows: [{ at: '2026-12-20T15:00:00Z', kind: 'saldo_inicial', bodega_code: 'BAQ-PPAL', qty: '4.000', balance: '4.000', ref_type: 'saldo_inicial', ref_id: null }] },
    }, ['operacion.inventario.ver'])
    renderWithSession(<KardexPage />)
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Buscar producto por SKU o nombre'), 'SX-MES')
    await user.click(await screen.findByRole('button', { name: 'Elegir SX-MES-0001-01 Mesa Roble' }))
    expect(await screen.findByText('Saldo inicial')).toBeInTheDocument()
    expect(calls(fetch, 'GET', '/api/v1/inventory/kardex')[0].url.searchParams.get('variant_id')).toBe('v1')
    expect(screen.getByRole('link', { name: 'Exportar CSV' }).getAttribute('href')).toContain('/api/v1/inventory/kardex.csv?variant_id=v1')
  })
})
