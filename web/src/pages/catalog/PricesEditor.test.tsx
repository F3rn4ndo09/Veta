import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { apiError, calls, json, mockFetch, renderWithSession } from '../../testing'
import { PricesEditor } from './PricesEditor'
import { productView } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const history = { items: [{ list: 'PUBLICO', price: '3190000.00', valid_from: '2026-12-01', created_at: '2026-12-01T10:00:00Z' }] }

describe('PricesEditor', () => {
  it('shows the history and sets a new price with its date as a string', async () => {
    const fetch = mockFetch({
      'GET /api/v1/catalog/variants/v1/prices': history,
      'PUT /api/v1/catalog/variants/v1/prices/PUBLICO': json(null, 204),
    }, ['operacion.catalogo.ver', 'operacion.catalogo.precios'])
    const onChange = vi.fn()
    renderWithSession(<PricesEditor variant={productView().variants[0]} onChange={onChange} />)
    expect(await screen.findByText('2026-12-01')).toBeInTheDocument()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Nuevo precio público (COP)'), '3290000')
    await user.type(screen.getByLabelText('Vigente desde'), '2027-01-01')
    await user.click(screen.getByRole('button', { name: 'Registrar precio' }))
    await vi.waitFor(() => expect(onChange).toHaveBeenCalled())
    expect(calls(fetch, 'PUT', '/api/v1/catalog/variants/v1/prices/PUBLICO')[0].body).toEqual({ price: '3290000.00', valid_from: '2027-01-01' })
  })

  it('shows a 409 price_exists as an error', async () => {
    mockFetch({
      'GET /api/v1/catalog/variants/v1/prices': history,
      'PUT /api/v1/catalog/variants/v1/prices/PUBLICO': apiError(409, 'price_exists', 'Ya hay un precio con esa fecha: use otra fecha de vigencia'),
    }, ['operacion.catalogo.ver', 'operacion.catalogo.precios'])
    renderWithSession(<PricesEditor variant={productView().variants[0]} onChange={() => {}} />)
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Nuevo precio público (COP)'), '3290000')
    await user.click(screen.getByRole('button', { name: 'Registrar precio' }))
    expect(await screen.findByText('Ya hay un precio con esa fecha: use otra fecha de vigencia')).toBeInTheDocument()
  })

  it('is read-only without operacion.catalogo.precios', async () => {
    mockFetch({ 'GET /api/v1/catalog/variants/v1/prices': history }, ['operacion.catalogo.ver'])
    renderWithSession(<PricesEditor variant={productView().variants[0]} onChange={() => {}} />)
    expect(await screen.findByText('2026-12-01')).toBeInTheDocument()
    expect(screen.queryByLabelText('Nuevo precio público (COP)')).not.toBeInTheDocument()
  })
})
