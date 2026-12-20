import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { apiError, json, mockFetch, renderWithSession } from '../../testing'
import { ProductForm } from './ProductForm'
import { categories, productView } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ProductForm', () => {
  it('shows the 422 of price next to the price field', async () => {
    mockFetch({
      'POST /api/v1/catalog/products': json(productView(), 201),
      'PUT /api/v1/catalog/variants/v1/prices/PUBLICO': apiError(422, 'price', 'El precio debe escribirse sin separador de miles'),
    }, ['operacion.catalogo.ver', 'operacion.catalogo.crear', 'operacion.catalogo.precios'])
    renderWithSession(<ProductForm categories={categories} onSaved={() => {}} />)
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Nombre'), 'Sofá Flavio')
    await user.selectOptions(screen.getByLabelText('Categoría'), 'c-sof')
    await user.type(screen.getByLabelText('Precio público (COP)'), '3.190.000')
    await user.click(screen.getByRole('button', { name: 'Crear producto' }))
    const price = screen.getByLabelText('Precio público (COP)')
    await vi.waitFor(() => expect(price).toHaveAccessibleDescription('El precio debe escribirse sin separador de miles'))
    expect(price).toHaveAttribute('aria-invalid', 'true')
  })

  it('sends money as a string', async () => {
    const fetch = mockFetch({
      'POST /api/v1/catalog/products': json(productView(), 201),
      'PUT /api/v1/catalog/variants/v1/prices/PUBLICO': json(null, 204),
      'GET /api/v1/catalog/products/p1': productView(),
    }, ['operacion.catalogo.ver', 'operacion.catalogo.crear', 'operacion.catalogo.precios'])
    const onSaved = vi.fn()
    renderWithSession(<ProductForm categories={categories} onSaved={onSaved} />)
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Nombre'), 'Sofá Flavio')
    await user.selectOptions(screen.getByLabelText('Categoría'), 'c-sof')
    await user.type(screen.getByLabelText('Precio público (COP)'), '3190000')
    await user.click(screen.getByRole('button', { name: 'Crear producto' }))
    await vi.waitFor(() => expect(onSaved).toHaveBeenCalled())
    const put = fetch.mock.calls.find(([u, i]) => String(u).includes('/prices/PUBLICO') && i?.method === 'PUT')!
    expect(JSON.parse(String(put[1]!.body))).toEqual({ price: '3190000.00' })
  })

  it('hides the publish switch without operacion.catalogo.publicar', async () => {
    mockFetch({}, ['operacion.catalogo.ver', 'operacion.catalogo.editar'])
    renderWithSession(<ProductForm product={productView()} categories={categories} onSaved={() => {}} />)
    await screen.findByLabelText('Nombre')
    expect(screen.queryByLabelText('Publicado en la web')).not.toBeInTheDocument()
  })

  it('shows the publish switch with operacion.catalogo.publicar', async () => {
    mockFetch({}, ['operacion.catalogo.ver', 'operacion.catalogo.editar', 'operacion.catalogo.publicar'])
    renderWithSession(<ProductForm product={productView()} categories={categories} onSaved={() => {}} />)
    expect(await screen.findByLabelText('Publicado en la web')).toBeInTheDocument()
  })
  it('rejects a lead time that is not a whole number instead of clearing it', async () => {
    const fetch = mockFetch({ 'PATCH /api/v1/catalog/products/p1': productView() }, ['operacion.catalogo.ver', 'operacion.catalogo.editar'])
    const onSaved = vi.fn()
    renderWithSession(<ProductForm product={productView()} categories={categories} onSaved={onSaved} />)
    const user = userEvent.setup()
    const lead = await screen.findByLabelText('Plazo de entrega (días)')
    await user.clear(lead)
    await user.type(lead, '12.5')
    await user.click(screen.getByRole('button', { name: 'Guardar cambios' }))
    expect(lead).toHaveAccessibleDescription('Escriba los días como número entero, o déjelo vacío')
    expect(fetch.mock.calls.some(([, i]) => i?.method === 'PATCH')).toBe(false)
    expect(onSaved).not.toHaveBeenCalled()
  })
})
