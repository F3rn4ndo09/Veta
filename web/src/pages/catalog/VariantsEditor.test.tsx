import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { calls, json, mockFetch, renderWithSession } from '../../testing'
import { VariantsEditor } from './VariantsEditor'
import { productView } from './fixtures'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('VariantsEditor', () => {
  it('adds a variant with its attributes parsed from "Name: value" lines', async () => {
    const fetch = mockFetch({ 'POST /api/v1/catalog/products/p1/variants': json({}, 201) }, ['operacion.catalogo.ver', 'operacion.catalogo.editar'])
    const onChange = vi.fn()
    renderWithSession(<VariantsEditor product={productView()} onChange={onChange} />)
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Atributos de la nueva variante'), 'Medidas: 240 cm{enter}Color: Arena')
    await user.click(screen.getByRole('button', { name: 'Agregar variante' }))
    await vi.waitFor(() => expect(onChange).toHaveBeenCalled())
    expect(calls(fetch, 'POST', '/api/v1/catalog/products/p1/variants')[0].body).toEqual({
      sku: '', attributes: { Medidas: '240 cm', Color: 'Arena' }, active: true,
    })
  })

  it('shows the average cost only with operacion.catalogo.costos', async () => {
    const p = productView()
    p.variants[0].avg_cost = '1500000.0000'
    mockFetch({}, ['operacion.catalogo.ver', 'operacion.catalogo.costos'])
    renderWithSession(<VariantsEditor product={p} onChange={() => {}} />)
    expect(await screen.findByText('Costo promedio')).toBeInTheDocument()
    cleanup()
    mockFetch({}, ['operacion.catalogo.ver'])
    renderWithSession(<VariantsEditor product={p} onChange={() => {}} />)
    await screen.findByText('SX-SOF-0001-01')
    expect(screen.queryByText('Costo promedio')).not.toBeInTheDocument()
  })
})
