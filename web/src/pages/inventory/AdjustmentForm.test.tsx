import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { apiError, calls, json, mockFetch, renderWithSession } from '../../testing'
import { AdjustmentForm } from './AdjustmentForm'
import { adjustment, bodegas } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const hits = { items: [{ id: 'v1', sku: 'SX-MES-0001-01', product_id: 'p1', product_name: 'Mesa Roble', item_type: 'stock', active: true }] }

async function fill(user: ReturnType<typeof userEvent.setup>) {
  await user.selectOptions(await screen.findByLabelText('Bodega'), 'b-baq')
  await user.type(screen.getByLabelText('Motivo'), 'Conteo físico')
  await user.type(screen.getByLabelText('Buscar producto por SKU o nombre'), 'mesa')
  await user.click(await screen.findByRole('button', { name: 'Agregar SX-MES-0001-01 Mesa Roble' }))
  await user.type(screen.getByLabelText('Cantidad (línea 1)'), '2.5')
  await user.type(screen.getByLabelText('Costo unitario (línea 1)'), '250000')
}

describe('AdjustmentForm', () => {
  it('sends quantities and costs as strings', async () => {
    const fetch = mockFetch({ 'GET /api/v1/catalog/variants': hits, 'POST /api/v1/inventory/adjustments': json(adjustment(), 201) }, ['operacion.inventario.ajustar'])
    const onSaved = vi.fn()
    renderWithSession(<AdjustmentForm bodegas={bodegas} onSaved={onSaved} />)
    const user = userEvent.setup()
    await fill(user)
    await user.click(screen.getByRole('button', { name: 'Crear ajuste' }))
    await vi.waitFor(() => expect(onSaved).toHaveBeenCalled())
    expect(calls(fetch, 'POST', '/api/v1/inventory/adjustments')[0].body).toEqual({
      bodega_id: 'b-baq', reason: 'Conteo físico',
      lines: [{ variant_id: 'v1', direction: 'entrada', qty: '2.5', unit_cost: '250000' }],
    })
  })

  it('shows a 422 on a line field next to that field', async () => {
    mockFetch({
      'GET /api/v1/catalog/variants': hits,
      'POST /api/v1/inventory/adjustments': apiError(422, 'lines[0].qty', 'La cantidad debe ser texto con punto decimal'),
    }, ['operacion.inventario.ajustar'])
    renderWithSession(<AdjustmentForm bodegas={bodegas} onSaved={() => {}} />)
    const user = userEvent.setup()
    await fill(user)
    await user.click(screen.getByRole('button', { name: 'Crear ajuste' }))
    await vi.waitFor(() => expect(screen.getByLabelText('Cantidad (línea 1)')).toHaveAccessibleDescription('La cantidad debe ser texto con punto decimal'))
  })
})
