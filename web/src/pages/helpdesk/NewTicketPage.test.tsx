import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { render } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { SessionProvider } from '../../auth/session'
import { calls, json, mockFetch } from '../../testing'
import { ticket } from './fixtures'
import { NewTicketPage } from './NewTicketPage'

afterEach(cleanup)

describe('NewTicketPage', () => {
  it('new ticket posts and navigates to detail', async () => {
    const fetch = mockFetch({
      'GET /api/v1/helpdesk/categories': { items: [{ id: 'c1', name: 'Impresoras y escáneres', active: true, sort: 1, owner_role_id: null }] },
      'GET /api/v1/helpdesk/sla': { items: [{ priority: 'media', response_minutes: 240, resolution_minutes: 1440, always: false }] },
      'POST /api/v1/helpdesk/tickets': () => json(ticket({ code: 'TIC-2026-0042' }), 201),
    })
    render(
      <MemoryRouter initialEntries={['/mesa-de-ayuda/nuevo']}>
        <SessionProvider>
          <Routes>
            <Route path="/mesa-de-ayuda/nuevo" element={<NewTicketPage />} />
            <Route path="/mesa-de-ayuda/:code" element={<p>detalle</p>} />
          </Routes>
        </SessionProvider>
      </MemoryRouter>,
    )
    fireEvent.change(await screen.findByLabelText('Categoría'), { target: { value: 'c1' } })
    expect(await screen.findByText(/Respuesta en 4 h y solución en 24 h, en horario laboral/)).toBeTruthy()
    fireEvent.change(screen.getByLabelText('Título'), { target: { value: 'No imprime' } })
    fireEvent.change(screen.getByLabelText('Descripción'), { target: { value: 'La impresora de caja no responde' } })
    fireEvent.click(screen.getByRole('button', { name: 'Crear ticket' }))
    expect(await screen.findByText('detalle')).toBeTruthy()
    await waitFor(() => expect(calls(fetch, 'POST', '/api/v1/helpdesk/tickets')).toHaveLength(1))
    expect(calls(fetch, 'POST', '/api/v1/helpdesk/tickets')[0].body).toMatchObject({
      category_id: 'c1', priority: 'media', title: 'No imprime', description: 'La impresora de caja no responde', attachments: [],
    })
  })
})
