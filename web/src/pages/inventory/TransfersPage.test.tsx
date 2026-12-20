import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import { mockFetch, renderWithSession } from '../../testing'
import { TransfersPage } from './TransfersPage'
import { bodegas, transfer } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const perms = ['operacion.inventario.ver', 'operacion.inventario.trasladar']

describe('TransfersPage', () => {
  it('offers Recibir only on dispatched transfers towards a bodega of the user sede', async () => {
    mockFetch({
      'GET /api/v1/bodegas': { items: bodegas },
      'GET /api/v1/inventory/transfers': {
        items: [
          transfer(),
          transfer({ id: 't2', number: 4, from_bodega_id: 'b-baq', from_code: 'BAQ-PPAL', from_sede_id: 's-baq', to_bodega_id: 'b-bog', to_code: 'BOG-PPAL', to_sede_id: 's-bog' }),
          transfer({ id: 't3', number: 5, status: 'recibido' }),
        ],
        total: 3,
      },
    }, perms, { sedes: ['s-baq'] })
    renderWithSession(<TransfersPage />)
    expect(await screen.findByRole('button', { name: 'Recibir traslado 3' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Recibir traslado 4' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Recibir traslado 5' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Anular traslado 4' })).toBeInTheDocument()
  })
})
