import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import { mockFetch, renderWithSession } from '../../testing'
import { ProductPage } from './ProductPage'
import { categories, productView } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const routes = {
  'GET /api/v1/catalog/categories': { items: categories },
  'GET /api/v1/catalog/products/p1': productView(),
  'GET /api/v1/catalog/variants/v1/prices': { items: [] },
}

describe('ProductPage', () => {
  it('loads the product with its variants and lets an editor save', async () => {
    mockFetch(routes, ['operacion.catalogo.ver', 'operacion.catalogo.editar'])
    renderWithSession(<ProductPage />, { path: '/catalogo/p1', route: '/catalogo/:id' })
    expect(await screen.findByRole('heading', { name: 'Sofá Flavio' })).toBeInTheDocument()
    expect(screen.getAllByText('SX-SOF-0001-01').length).toBeGreaterThan(0)
    expect(screen.getByRole('button', { name: 'Guardar cambios' })).toBeInTheDocument()
  })

  it('is read-only without operacion.catalogo.editar', async () => {
    mockFetch(routes, ['operacion.catalogo.ver'])
    renderWithSession(<ProductPage />, { path: '/catalogo/p1', route: '/catalogo/:id' })
    expect(await screen.findByRole('heading', { name: 'Sofá Flavio' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Guardar cambios' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Cargar imagen' })).not.toBeInTheDocument()
  })

  it('shows the create form at /catalogo/nuevo', async () => {
    mockFetch(routes, ['operacion.catalogo.ver', 'operacion.catalogo.crear'])
    renderWithSession(<ProductPage />, { path: '/catalogo/nuevo', route: '/catalogo/nuevo' })
    expect(await screen.findByRole('button', { name: 'Crear producto' })).toBeInTheDocument()
  })
})
