import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { calls, mockFetch, renderWithSession } from '../../testing'
import { ticket } from './fixtures'
import { TicketsPage } from './TicketsPage'

afterEach(cleanup)

describe('TicketsPage', () => {
  it('lists my tickets with SLA badge', async () => {
    const fetch = mockFetch({
      'GET /api/v1/helpdesk/tickets': { items: [ticket(), ticket({ id: 't2', code: 'TIC-2026-0002', title: 'Sin internet', overdue: true, priority: 'critica' })], total: 2 },
    })
    renderWithSession(<TicketsPage />, { path: '/mesa-de-ayuda' })
    const row = (await screen.findByText('Sin internet')).closest('tr')!
    expect(within(row).getByText('Vencido')).toBeTruthy()
    expect(within(row).getByText('Crítica')).toBeTruthy()
    expect(within(screen.getByText('No imprime').closest('tr')!).getByText(/^Quedan/)).toBeTruthy()
    expect(calls(fetch, 'GET', '/api/v1/helpdesk/tickets')[0].url.searchParams.get('scope')).toBe('mine')
    expect(screen.queryByRole('link', { name: 'Bandeja' })).toBeNull()
    expect(screen.getByRole('link', { name: 'Nuevo ticket' })).toBeTruthy()
  })

  it('attender sees Bandeja tab and summary', async () => {
    const fetch = mockFetch({
      'GET /api/v1/helpdesk/tickets': { items: [ticket({ assignee: { id: 'u9', name: 'Luis' } })], total: 1 },
      'GET /api/v1/helpdesk/summary': { open: 7, unassigned: 3, overdue: 2, mine: 4 },
      'GET /api/v1/helpdesk/attenders': { items: [] },
      'GET /api/v1/helpdesk/categories': { items: [] },
    }, ['servicio.mesa.atender'])
    renderWithSession(<TicketsPage />, { path: '/mesa-de-ayuda?vista=bandeja' })
    expect(await screen.findByText('Luis')).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Bandeja' }).getAttribute('aria-current')).toBe('page')
    const summary = await screen.findByRole('list', { name: 'Resumen de la bandeja' })
    expect(within(summary).getByText('Sin asignar').parentElement?.textContent).toContain('3')
    expect(within(summary).getByText('Vencidos').parentElement?.textContent).toContain('2')
    expect(calls(fetch, 'GET', '/api/v1/helpdesk/tickets')[0].url.searchParams.get('scope')).toBe('all')
    fireEvent.change(screen.getByLabelText('Asignado'), { target: { value: 'none' } })
    await waitFor(() => expect(calls(fetch, 'GET', '/api/v1/helpdesk/tickets').at(-1)?.url.searchParams.get('assignee')).toBe('none'))
  })
})
