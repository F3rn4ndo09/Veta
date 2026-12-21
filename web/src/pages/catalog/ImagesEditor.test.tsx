import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { calls, json, mockFetch, renderWithSession } from '../../testing'
import { ImagesEditor } from './ImagesEditor'
import type { Image } from './types'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const img = (id: string, position: number): Image => ({
  id, product_id: 'p1', variant_id: null, file_sha256: id.repeat(64).slice(0, 64), position, alt: 'Foto ' + id, url: '/api/v1/files/' + id,
})

describe('ImagesEditor', () => {
  it('moves an image up with the button and sends the new order', async () => {
    const fetch = mockFetch({ 'PUT /api/v1/catalog/products/p1/images/order': json(null, 204) }, ['operacion.catalogo.ver', 'operacion.catalogo.editar'])
    const onChange = vi.fn()
    renderWithSession(<ImagesEditor productId="p1" images={[img('a', 1), img('b', 2), img('c', 3)]} onChange={onChange} />)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Subir imagen 2' }))
    await vi.waitFor(() => expect(calls(fetch, 'PUT', '/api/v1/catalog/products/p1/images/order')).toHaveLength(1))
    expect(calls(fetch, 'PUT', '/api/v1/catalog/products/p1/images/order')[0].body).toEqual(['b', 'a', 'c'])
    expect(onChange).toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Subir imagen 1' })).toBeDisabled()
  })

  it('requires the alternative text before uploading', async () => {
    const fetch = mockFetch({}, ['operacion.catalogo.ver', 'operacion.catalogo.editar'])
    renderWithSession(<ImagesEditor productId="p1" images={[]} onChange={() => {}} />)
    const user = userEvent.setup()
    const file = new File([new Uint8Array([137, 80, 78, 71])], 'foto.png', { type: 'image/png' })
    await user.upload(await screen.findByLabelText('Archivo de imagen'), file)
    await user.click(screen.getByRole('button', { name: 'Cargar imagen' }))
    expect(await screen.findByText('Escriba el texto alternativo: describe la imagen para quien no la ve.')).toBeInTheDocument()
    expect(calls(fetch, 'POST', '/api/v1/files')).toHaveLength(0)
  })
})
