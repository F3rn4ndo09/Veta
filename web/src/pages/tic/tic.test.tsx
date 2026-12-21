import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { resetModules } from '../../layout/useModules'
import { calls, json, mockFetch, renderWithSession } from '../../testing'
import { BackupsPage } from './BackupsPage'
import { ErrorsPage } from './ErrorsPage'
import { ModulesPage } from './ModulesPage'
import { PerformancePage } from './PerformancePage'
import { SettingsPage } from './SettingsPage'

afterEach(() => {
  cleanup()
  resetModules()
})

const modules = (mesa: boolean) => ({
  items: [
    { key: 'terceros', label: 'Terceros', description: 'Clientes y proveedores', enabled: true },
    { key: 'catalogo', label: 'Catálogo e inventario', description: 'Productos', enabled: true },
    { key: 'mesa', label: 'Mesa de ayuda', description: 'Tickets', enabled: mesa },
  ],
})

const settings = {
  empresa: { razon_social: 'Supellex Home', nit: '901234567', dv: '1', telefono: '', correo: '' },
  horario_laboral: { zona: 'America/Bogota', dias: [{ dia: 1, inicio: '08:00', fin: '18:00' }, { dia: 6, inicio: '09:00', fin: '13:00' }] },
}

describe('Gestión TIC', () => {
  it('toggle module puts enabled', async () => {
    const fetch = mockFetch({
      'GET /api/v1/modules': modules(true),
      'PUT /api/v1/modules/mesa': () => json(modules(false)),
    }, ['sistema.modulos.editar'])
    renderWithSession(<ModulesPage />, { path: '/tic/modulos' })
    const toggle = await screen.findByRole('switch', { name: 'Mesa de ayuda' })
    expect(toggle.getAttribute('aria-checked')).toBe('true')
    fireEvent.click(toggle)
    await waitFor(() => expect(calls(fetch, 'PUT', '/api/v1/modules/mesa')).toHaveLength(1))
    expect(calls(fetch, 'PUT', '/api/v1/modules/mesa')[0].body).toEqual({ enabled: false })
    await waitFor(() => expect(screen.getByRole('switch', { name: 'Mesa de ayuda' }).getAttribute('aria-checked')).toBe('false'))
  })

  it('settings validates schedule', async () => {
    const fetch = mockFetch({ 'GET /api/v1/settings': settings, 'PUT /api/v1/settings/horario_laboral': (_u, init) => json(JSON.parse(String(init.body))) }, ['sistema.configuracion.editar'])
    renderWithSession(<SettingsPage />, { path: '/tic/configuracion' })
    fireEvent.click(await screen.findByRole('tab', { name: 'Horario laboral' }))
    fireEvent.change(screen.getByLabelText('Fin del sábado'), { target: { value: '08:00' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar horario' }))
    expect(await screen.findByText('Sábado: el inicio debe ser anterior al fin.')).toBeTruthy()
    expect(calls(fetch, 'PUT', '/api/v1/settings/horario_laboral')).toHaveLength(0)
    fireEvent.change(screen.getByLabelText('Fin del sábado'), { target: { value: '12:00' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Domingo' }))
    fireEvent.click(screen.getByRole('button', { name: 'Guardar horario' }))
    await waitFor(() => expect(calls(fetch, 'PUT', '/api/v1/settings/horario_laboral')).toHaveLength(1))
    expect(calls(fetch, 'PUT', '/api/v1/settings/horario_laboral')[0].body).toEqual({
      zona: 'America/Bogota',
      dias: [{ dia: 1, inicio: '08:00', fin: '18:00' }, { dia: 6, inicio: '09:00', fin: '12:00' }, { dia: 7, inicio: '08:00', fin: '18:00' }],
    })
  })

  it('sla edit puts', async () => {
    const sla = { items: [{ priority: 'media', response_minutes: 240, resolution_minutes: 1440, always: false }] }
    const fetch = mockFetch({
      'GET /api/v1/settings': settings,
      'GET /api/v1/helpdesk/categories': { items: [] },
      'GET /api/v1/helpdesk/sla': sla,
      'PUT /api/v1/helpdesk/sla/media': sla,
    }, ['servicio.mesa.configurar'])
    renderWithSession(<SettingsPage />, { path: '/tic/configuracion' })
    const row = (await screen.findByRole('rowheader', { name: 'Media' })).closest('tr')!
    fireEvent.change(within(row).getByLabelText('Respuesta (horas) de Media'), { target: { value: '2' } })
    fireEvent.click(within(row).getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(calls(fetch, 'PUT', '/api/v1/helpdesk/sla/media')).toHaveLength(1))
    expect(calls(fetch, 'PUT', '/api/v1/helpdesk/sla/media')[0].body).toEqual({ priority: 'media', response_minutes: 120, resolution_minutes: 1440, always: false })
    expect(screen.queryByRole('tab', { name: 'Empresa' })).toBeNull()
  })

  it('errors resolve', async () => {
    const err = { fingerprint: 'abc', source: 'server', message: 'panic: nil map', detail: 'goroutine 1', path: 'GET /api/v1/x', first_seen: '2026-12-20T10:00:00Z', last_seen: '2026-12-21T10:00:00Z', count: 4, last_request_id: 'req-1', resolved_at: null }
    const fetch = mockFetch({
      'GET /api/v1/telemetry/errors': (u) => json(u.searchParams.get('status') === 'resolved' ? { items: [], open: 0, dropped: 0 } : { items: [err], open: 1, dropped: 0 }),
      'POST /api/v1/telemetry/errors/abc/resolve': new Response(null, { status: 204 }),
    }, ['sistema.errores.ver'])
    renderWithSession(<ErrorsPage />, { path: '/tic/errores' })
    const row = (await screen.findByText('panic: nil map')).closest('li')!
    expect(within(row).getByText('4 veces')).toBeTruthy()
    fireEvent.click(within(row).getByRole('button', { name: 'Marcar resuelto' }))
    await waitFor(() => expect(calls(fetch, 'POST', '/api/v1/telemetry/errors/abc/resolve')).toHaveLength(1))
    await waitFor(() => expect(screen.queryByText('panic: nil map')).toBeNull())
  })

  it('performance period switch', async () => {
    const report = (count: number) => ({ period: '1d', totals: { count, avg_ms: 40, slow: 1, errors: 0 }, routes: [{ method: 'GET', pattern: 'GET /api/v1/terceros', count, avg_ms: 40, p95_ms: 100, max_ms: 1300, errors: 0, slow: 1 }], slow: [] })
    const fetch = mockFetch({
      'GET /api/v1/telemetry/performance': (u) => json(report(u.searchParams.get('period') === '7d' ? 700 : 100)),
    }, ['sistema.rendimiento.ver'])
    renderWithSession(<PerformancePage />, { path: '/tic/rendimiento' })
    expect(await screen.findByRole('rowheader', { name: 'GET /api/v1/terceros' })).toBeTruthy()
    fireEvent.click(screen.getByRole('radio', { name: '7 días' }))
    await waitFor(() => expect(calls(fetch, 'GET', '/api/v1/telemetry/performance').at(-1)?.url.searchParams.get('period')).toBe('7d'))
    expect(await screen.findAllByText('700')).not.toHaveLength(0)
  })

  it('backups shows al día state', async () => {
    const run = { id: 1, kind: 'diff', status: 'ok', source: 'timer', label: '20261221-043601F_20261221-063001D', started_at: '2026-12-21T06:30:00Z', finished_at: '2026-12-21T06:31:00Z', message: '' }
    mockFetch({ 'GET /api/v1/backups': { state: 'al_dia', last_ok: run, runs: [run] } }, ['sistema.respaldos.ver'])
    renderWithSession(<BackupsPage />, { path: '/tic/respaldos' })
    expect(await screen.findByText('Al día')).toBeTruthy()
    expect(screen.getAllByText('20261221-043601F_20261221-063001D').length).toBeGreaterThan(0)
  })
})
