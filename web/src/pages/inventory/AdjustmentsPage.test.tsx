import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { calls, json, mockFetch, renderWithSession } from '../../testing'
import { AdjustmentsPage } from './AdjustmentsPage'
import { adjustment, bodegas } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const perms = ['operacion.inventario.ver', 'operacion.inventario.ajustar', 'operacion.inventario.aprobar']

describe('AdjustmentsPage', () => {
  it('hides Aprobar on an adjustment created by the current user', async () => {
    mockFetch({ 'GET /api/v1/bodegas': { items: bodegas }, 'GET /api/v1/inventory/adjustments': { items: [adjustment({ created_by: 'u1' })], total: 1 } }, perms)
    renderWithSession(<AdjustmentsPage />)
    expect(await screen.findByText('Conteo físico')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Aprobar ajuste 7' })).not.toBeInTheDocument()
    expect(screen.getByText('Lo debe aprobar otra persona.')).toBeInTheDocument()
  })

  it('approves an adjustment of someone else with a note', async () => {
    const fetch = mockFetch({
      'GET /api/v1/bodegas': { items: bodegas },
      'GET /api/v1/inventory/adjustments': { items: [adjustment()], total: 1 },
      'POST /api/v1/inventory/adjustments/a1/approve': json(adjustment({ status: 'aprobado' })),
    }, perms)
    renderWithSession(<AdjustmentsPage />)
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Nota de la decisión (ajuste 7)'), 'Verificado')
    await user.click(screen.getByRole('button', { name: 'Aprobar ajuste 7' }))
    await vi.waitFor(() => expect(calls(fetch, 'POST', '/api/v1/inventory/adjustments/a1/approve')).toHaveLength(1))
    expect(calls(fetch, 'POST', '/api/v1/inventory/adjustments/a1/approve')[0].body).toEqual({ note: 'Verificado' })
  })
})
