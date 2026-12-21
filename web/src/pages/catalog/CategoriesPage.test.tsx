import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { calls, json, mockFetch, renderWithSession } from '../../testing'
import { CategoriesPage } from './CategoriesPage'
import { categories } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('CategoriesPage', () => {
  it('lists categories and creates one with an uppercase code', async () => {
    const fetch = mockFetch({
      'GET /api/v1/catalog/categories': { items: categories },
      'POST /api/v1/catalog/categories': json({ id: 'c-mes', code: 'MES', name: 'Mesas', parent_id: null, position: 0, active: true }, 201),
    }, ['operacion.catalogo.ver', 'operacion.catalogo.editar'])
    renderWithSession(<CategoriesPage />)
    expect(await screen.findByRole('cell', { name: 'Sofás' })).toBeInTheDocument()
    const user = userEvent.setup()
    const form = screen.getByRole('form', { name: 'Nueva categoría' })
    await user.type(within(form).getByLabelText('Código'), 'mes')
    await user.type(within(form).getByLabelText('Nombre'), 'Mesas')
    await user.click(within(form).getByRole('button', { name: 'Crear categoría' }))
    await vi.waitFor(() => expect(calls(fetch, 'POST', '/api/v1/catalog/categories')).toHaveLength(1))
    expect(calls(fetch, 'POST', '/api/v1/catalog/categories')[0].body).toEqual({ code: 'MES', name: 'Mesas', parent_id: null, position: 0 })
  })

  it('hides the form without operacion.catalogo.editar', async () => {
    mockFetch({ 'GET /api/v1/catalog/categories': { items: categories } }, ['operacion.catalogo.ver'])
    renderWithSession(<CategoriesPage />)
    expect(await screen.findByRole('cell', { name: 'Sofás' })).toBeInTheDocument()
    expect(screen.queryByRole('form', { name: 'Nueva categoría' })).not.toBeInTheDocument()
  })
})
