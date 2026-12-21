import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { calls, json, mockFetch, renderWithSession } from '../../testing'
import { detail } from './fixtures'
import { TicketPage } from './TicketPage'

afterEach(cleanup)

const route = { path: '/mesa-de-ayuda/TIC-2026-0001', route: '/mesa-de-ayuda/:code' }

describe('TicketPage', () => {
  it('detail hides internal toggle for requester', async () => {
    mockFetch({ 'GET /api/v1/helpdesk/tickets/TIC-2026-0001': detail() })
    renderWithSession(<TicketPage />, route)
    expect(await screen.findByRole('heading', { name: /No imprime/ })).toBeTruthy()
    expect(screen.getByLabelText('Comentario')).toBeTruthy()
    expect(screen.queryByLabelText('Nota interna (solo quienes atienden)')).toBeNull()
    expect(screen.getByRole('button', { name: 'Cancelar ticket' })).toBeTruthy()
  })

  it('shows internal notes apart for attenders', async () => {
    mockFetch({
      'GET /api/v1/helpdesk/tickets/TIC-2026-0001': detail({
        timeline: [{ type: 'comment', at: '2026-12-21T10:05:00Z', author: { id: 'u9', name: 'Luis' }, body: 'Revisar tóner', internal: true }],
        can: { comment: true, internal: true, assign: true, edit: true, statuses: ['en_proceso', 'en_espera', 'resuelto', 'cancelado'] },
      }),
      'GET /api/v1/helpdesk/attenders': { items: [{ id: 'u9', name: 'Luis' }] },
      'GET /api/v1/helpdesk/categories': { items: [] },
    }, ['servicio.mesa.atender'])
    renderWithSession(<TicketPage />, route)
    expect(await screen.findByText('Revisar tóner')).toBeTruthy()
    expect(screen.getByText('Interna')).toBeTruthy()
    expect(screen.getByLabelText('Nota interna (solo quienes atienden)')).toBeTruthy()
  })

  it('resolve requires solution', async () => {
    const fetch = mockFetch({
      'GET /api/v1/helpdesk/tickets/TIC-2026-0001': detail({
        status: 'en_proceso',
        can: { comment: true, internal: true, assign: true, edit: true, statuses: ['en_espera', 'resuelto', 'cancelado'] },
      }),
      'GET /api/v1/helpdesk/attenders': { items: [] },
      'GET /api/v1/helpdesk/categories': { items: [] },
      'POST /api/v1/helpdesk/tickets/TIC-2026-0001/status': () => json(detail({ status: 'resuelto', solution: 'Se cambió el tóner', can: { comment: true, internal: true, assign: true, edit: true, statuses: [] } })),
    }, ['servicio.mesa.atender'])
    renderWithSession(<TicketPage />, route)
    fireEvent.click(await screen.findByRole('button', { name: 'Marcar resuelto' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar' }))
    expect(await screen.findByText('Describa la solución.')).toBeTruthy()
    expect(calls(fetch, 'POST', '/api/v1/helpdesk/tickets/TIC-2026-0001/status')).toHaveLength(0)
    fireEvent.change(screen.getByLabelText('Solución'), { target: { value: 'Se cambió el tóner' } })
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar' }))
    await waitFor(() => expect(calls(fetch, 'POST', '/api/v1/helpdesk/tickets/TIC-2026-0001/status')).toHaveLength(1))
    expect(calls(fetch, 'POST', '/api/v1/helpdesk/tickets/TIC-2026-0001/status')[0].body).toEqual({ status: 'resuelto', solution: 'Se cambió el tóner', reason: '' })
    expect(await screen.findByText('Se cambió el tóner', { selector: 'p' })).toBeTruthy()
  })
})
