import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { apiError, calls, json, mockFetch, renderWithSession } from '../testing'
import { BodegasPage } from './BodegasPage'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const sedes = { items: [{ id: 's-baq', code: 'BAQ', name: 'Barranquilla', municipio_dane: '08001', address: '', phone: null, active: true }] }
const bodegas = { items: [{ id: 'b-baq', code: 'BAQ-PPAL', name: 'Principal Barranquilla', sede_id: 's-baq', sede_code: 'BAQ', active: true }] }

describe('BodegasPage', () => {
  it('creates a bodega in a sede', async () => {
    const fetch = mockFetch({
      'GET /api/v1/bodegas': bodegas,
      'GET /api/v1/sedes': sedes,
      'POST /api/v1/bodegas': json({ ...bodegas.items[0], id: 'b2', code: 'BAQ-TALLER', name: 'Taller' }, 201),
    }, ['core.bodegas.ver', 'core.bodegas.editar', 'core.sedes.ver'])
    renderWithSession(<BodegasPage />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: '+ Nueva bodega' }))
    await user.selectOptions(await screen.findByLabelText('Sede'), 's-baq')
    await user.type(screen.getByLabelText('Código'), 'baq-taller')
    await user.type(screen.getByLabelText('Nombre'), 'Taller')
    await user.click(screen.getByRole('button', { name: 'Guardar' }))
    await vi.waitFor(() => expect(calls(fetch, 'POST', '/api/v1/bodegas')).toHaveLength(1))
    expect(calls(fetch, 'POST', '/api/v1/bodegas')[0].body).toEqual({ code: 'BAQ-TALLER', name: 'Taller', sede_id: 's-baq' })
  })

  it('shows why a bodega with stock cannot be deactivated', async () => {
    mockFetch({
      'GET /api/v1/bodegas': bodegas,
      'GET /api/v1/sedes': sedes,
      'PATCH /api/v1/bodegas/b-baq': apiError(422, 'active', 'La bodega tiene existencias o traslados en camino'),
    }, ['core.bodegas.ver', 'core.bodegas.editar'])
    renderWithSession(<BodegasPage />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Editar bodega BAQ-PPAL' }))
    await user.click(screen.getByLabelText('Bodega activa'))
    await user.click(screen.getByRole('button', { name: 'Guardar' }))
    expect(await screen.findByText('La bodega tiene existencias o traslados en camino')).toBeInTheDocument()
  })
})
