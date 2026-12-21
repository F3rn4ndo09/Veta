import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { json, mockFetch, renderWithSession } from '../../testing'
import { InitialBalancesPage } from './InitialBalancesPage'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const csv = () => new File(['sku,bodega,cantidad,costo_unitario\nSX-MES-0001-01,BAQ-PPAL,4,250000\nNO-EXISTE,BAQ-PPAL,1,1\n'], 'saldos.csv', { type: 'text/csv' })

describe('InitialBalancesPage', () => {
  it('shows the report by line and does not offer to confirm a bad file', async () => {
    const fetch = mockFetch({
      'POST /api/v1/inventory/initial-balances': json({ error: { code: 'invalid_file', message: 'El archivo tiene errores; no se aplicó ninguna línea' }, lines: 0, applied: 0, errors: ['línea 3: SKU no existe'] }, 422),
    }, ['operacion.inventario.ajustar'])
    renderWithSession(<InitialBalancesPage />)
    const user = userEvent.setup()
    await user.upload(await screen.findByLabelText('Archivo CSV'), csv())
    await user.click(screen.getByRole('button', { name: 'Revisar archivo' }))
    expect(await screen.findByText('línea 3: SKU no existe')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Confirmar carga/ })).not.toBeInTheDocument()
    expect(new URL(String(fetch.mock.calls.at(-1)![0]), 'http://x').searchParams.get('dry_run')).toBe('true')
  })

  it('confirms a clean file after the preview', async () => {
    const fetch = mockFetch({
      'POST /api/v1/inventory/initial-balances': (url) =>
        json(url.searchParams.get('dry_run') === 'true' ? { lines: 1, applied: 0, errors: [] } : { lines: 1, applied: 1, errors: [] }),
    }, ['operacion.inventario.ajustar'])
    renderWithSession(<InitialBalancesPage />)
    const user = userEvent.setup()
    await user.upload(await screen.findByLabelText('Archivo CSV'), csv())
    await user.click(screen.getByRole('button', { name: 'Revisar archivo' }))
    await user.click(await screen.findByRole('button', { name: 'Confirmar carga de 1 línea' }))
    expect(await screen.findByText('Se cargó 1 línea de saldo inicial.')).toBeInTheDocument()
    expect(fetch.mock.calls.filter(([u]) => String(u).includes('initial-balances'))).toHaveLength(2)
  })
})
