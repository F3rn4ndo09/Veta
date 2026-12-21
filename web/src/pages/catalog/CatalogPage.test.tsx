import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { calls, mockFetch, renderWithSession } from '../../testing'
import { CatalogPage } from './CatalogPage'
import { categories, summary } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('CatalogPage', () => {
  it('searches by q once typing pauses for 300 ms', async () => {
    const fetch = mockFetch({
      'GET /api/v1/catalog/categories': { items: categories },
      'GET /api/v1/catalog/products': (url) =>
        new Response(JSON.stringify({ items: url.searchParams.get('q') === 'SX-SOF' ? [summary] : [], total: url.searchParams.get('q') === 'SX-SOF' ? 1 : 0 }), { status: 200 }),
    }, ['operacion.catalogo.ver'])
    renderWithSession(<CatalogPage />)
    const box = await screen.findByLabelText('Buscar por nombre o SKU')
    await userEvent.setup().type(box, 'SX-SOF')
    expect(await screen.findByText('SX-SOF-0001-01')).toBeInTheDocument()
    const searches = calls(fetch, 'GET', '/api/v1/catalog/products').filter((c) => c.url.searchParams.get('q'))
    expect(searches.map((c) => c.url.searchParams.get('q'))).toEqual(['SX-SOF'])
    expect(searches[0].url.searchParams.get('limit')).toBe('20')
  })

  it('filters by category, type and published', async () => {
    const fetch = mockFetch({
      'GET /api/v1/catalog/categories': { items: categories },
      'GET /api/v1/catalog/products': { items: [], total: 0 },
    }, ['operacion.catalogo.ver'])
    renderWithSession(<CatalogPage />)
    const user = userEvent.setup()
    await screen.findByRole('option', { name: 'Camas' })
    await user.selectOptions(screen.getByLabelText('Categoría'), 'c-cam')
    await user.selectOptions(screen.getByLabelText('Tipo'), 'stock')
    await user.selectOptions(screen.getByLabelText('Publicado'), 'true')
    await vi.waitFor(() => {
      const last = calls(fetch, 'GET', '/api/v1/catalog/products').at(-1)!.url.searchParams
      expect([last.get('category_id'), last.get('item_type'), last.get('published')]).toEqual(['c-cam', 'stock', 'true'])
    })
  })
})
