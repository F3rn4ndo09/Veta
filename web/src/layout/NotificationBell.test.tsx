import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { calls, mockFetch, renderWithSession } from '../testing'
import { NotificationBell } from './NotificationBell'

afterEach(cleanup)

const items = [
  { id: 2, kind: 'helpdesk.assigned', title: 'Le asignaron TIC-2026-0002', body: 'No imprime', link: '/mesa-de-ayuda/TIC-2026-0002', read_at: null, created_at: '2026-12-21T10:00:00Z' },
  { id: 1, kind: 'helpdesk.comment', title: 'Nuevo comentario', body: '', link: '/mesa-de-ayuda/TIC-2026-0001', read_at: '2026-12-21T09:00:00Z', created_at: '2026-12-21T08:00:00Z' },
]

describe('NotificationBell', () => {
  it('shows the unread count', async () => {
    mockFetch({ 'GET /api/v1/notifications': { items, unread: 3 } })
    renderWithSession(<NotificationBell />)
    expect(await screen.findByRole('button', { name: 'Avisos: 3 sin leer' })).toBeTruthy()
  })

  it('«Marcar todas como leídas» posts read-all', async () => {
    const fetch = mockFetch({
      'GET /api/v1/notifications': { items, unread: 1 },
      'POST /api/v1/notifications/read-all': new Response(null, { status: 204 }),
    })
    renderWithSession(<NotificationBell />)
    fireEvent.click(await screen.findByRole('button', { name: 'Avisos: 1 sin leer' }))
    expect(await screen.findByText('Le asignaron TIC-2026-0002')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Marcar todas como leídas' }))
    await waitFor(() => expect(calls(fetch, 'POST', '/api/v1/notifications/read-all')).toHaveLength(1))
    expect(await screen.findByRole('button', { name: 'Avisos' })).toBeTruthy()
  })
})
