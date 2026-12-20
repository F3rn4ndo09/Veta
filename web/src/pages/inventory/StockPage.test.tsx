import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { calls, mockFetch, renderWithSession } from '../../testing'
import { StockPage } from './StockPage'
import { bodegas } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const stock = {
  items: [{ bodega_id: 'b-baq', bodega_code: 'BAQ-PPAL', variant_id: 'v1', sku: 'SX-MES-0001-01', product_name: 'Mesa Roble', on_hand: '4.000', in_transit: '0.000' }],
  total: 1,
}

describe('StockPage', () => {
  it('offers only the bodegas of the user sedes and filters by code', async () => {
    const fetch = mockFetch({ 'GET /api/v1/bodegas': { items: bodegas }, 'GET /api/v1/inventory/stock': stock }, ['operacion.inventario.ver'], { sedes: ['s-baq'] })
    renderWithSession(<StockPage />)
    expect(await screen.findByText('Mesa Roble')).toBeInTheDocument()
    const select = screen.getByLabelText('Bodega')
    await vi.waitFor(() => expect(within(select).getByRole('option', { name: /BAQ-PPAL/ })).toBeInTheDocument())
    expect(within(select).queryByRole('option', { name: /BOG-PPAL/ })).not.toBeInTheDocument()
    await userEvent.setup().selectOptions(select, 'BAQ-PPAL')
    await vi.waitFor(() => expect(calls(fetch, 'GET', '/api/v1/inventory/stock').at(-1)!.url.searchParams.get('bodega')).toBe('BAQ-PPAL'))
  })

  it('hides costs that the API does not send', async () => {
    mockFetch({ 'GET /api/v1/bodegas': { items: bodegas }, 'GET /api/v1/inventory/stock': stock }, ['operacion.inventario.ver'])
    renderWithSession(<StockPage />)
    await screen.findByText('Mesa Roble')
    expect(screen.queryByText('Costo promedio')).not.toBeInTheDocument()
  })
})
