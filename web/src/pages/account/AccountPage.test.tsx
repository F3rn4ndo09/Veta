import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { calls, json, mockFetch, renderWithSession } from '../../testing'
import { AccountPage } from './AccountPage'

afterEach(cleanup)

const user = { id: 'u1', email: 'ana@supellex.co', full_name: 'Ana Pérez', phone: '3001234567', job_title: 'Asesora', totp_enabled: false, active: true }
const account = (over: object = {}) => ({ user, roles: [{ key: 'asesor_comercial', name: 'Asesor comercial', sede: 'Barranquilla' }], mfa_required: false, mfa_available: true, ...over })
const sessions = {
  current: 's1',
  items: [
    { id: 's1', created_at: '2026-12-21T08:00:00Z', last_seen_at: '2026-12-21T10:00:00Z', expires_at: '2026-12-21T20:00:00Z', ip: '192.168.40.10', user_agent: 'Mozilla/5.0 (Windows NT 10.0) Chrome/130' },
    { id: 's2', created_at: '2026-12-20T08:00:00Z', last_seen_at: '2026-12-20T09:00:00Z', expires_at: '2026-12-20T20:00:00Z', ip: '100.64.0.7', user_agent: 'Mozilla/5.0 (iPhone) Safari/604' },
  ],
}

describe('AccountPage', () => {
  it('shows profile and saves', async () => {
    const fetch = mockFetch({
      'GET /api/v1/account': account(),
      'GET /api/v1/account/sessions': sessions,
      'PATCH /api/v1/account': () => json(account({ user: { ...user, phone: '3109998877' } })),
    })
    renderWithSession(<AccountPage />, { path: '/cuenta' })
    expect(await screen.findByDisplayValue('Ana Pérez')).toBeTruthy()
    expect(screen.getByText('ana@supellex.co')).toBeTruthy()
    expect(screen.getByText(/Asesor comercial/)).toBeTruthy()
    fireEvent.change(screen.getByLabelText('Teléfono'), { target: { value: '3109998877' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar perfil' }))
    await waitFor(() => expect(calls(fetch, 'PATCH', '/api/v1/account')).toHaveLength(1))
    expect(calls(fetch, 'PATCH', '/api/v1/account')[0].body).toEqual({ full_name: 'Ana Pérez', phone: '3109998877', job_title: 'Asesora' })
    expect(await screen.findByText('Perfil guardado.')).toBeTruthy()
  })

  it('lists sessions and revokes one', async () => {
    const fetch = mockFetch({
      'GET /api/v1/account': account(),
      'GET /api/v1/account/sessions': sessions,
      'DELETE /api/v1/account/sessions/s2': new Response(null, { status: 204 }),
    })
    renderWithSession(<AccountPage />, { path: '/cuenta' })
    const list = await screen.findByRole('list', { name: 'Sesiones abiertas' })
    const current = within(list).getByText('192.168.40.10').closest('li')!
    expect(within(current).getByText('Esta sesión')).toBeTruthy()
    expect(within(current).queryByRole('button', { name: /Cerrar/ })).toBeNull()
    fireEvent.click(within(list).getByRole('button', { name: 'Cerrar la sesión de iPhone · Safari' }))
    await waitFor(() => expect(calls(fetch, 'DELETE', '/api/v1/account/sessions/s2')).toHaveLength(1))
    await waitFor(() => expect(within(list).queryByText('100.64.0.7')).toBeNull())
  })

  it('enable MFA shows QR and confirms', async () => {
    const fetch = mockFetch({
      'GET /api/v1/account': account(),
      'GET /api/v1/account/sessions': sessions,
      'POST /api/v1/auth/mfa/enroll': { secret_uri: 'otpauth://totp/Veta:ana@supellex.co?secret=JBSWY3DPEHPK3PXP&issuer=Veta' },
      'POST /api/v1/auth/mfa/confirm': { recovery_codes: ['aaaa-bbbb', 'cccc-dddd'] },
    })
    renderWithSession(<AccountPage />, { path: '/cuenta' })
    fireEvent.click(await screen.findByRole('button', { name: 'Activar verificación en dos pasos' }))
    expect(await screen.findByRole('img', { name: 'Código QR para la aplicación de autenticación' })).toBeTruthy()
    expect(screen.getByText('JBSW Y3DP EHPK 3PXP')).toBeTruthy()
    fireEvent.change(screen.getByLabelText('Código de 6 dígitos'), { target: { value: '123456' } })
    fireEvent.click(screen.getByRole('button', { name: 'Activar' }))
    expect(await screen.findByRole('list', { name: 'Códigos de recuperación' })).toBeTruthy()
    expect(calls(fetch, 'POST', '/api/v1/auth/mfa/confirm')[0].body).toEqual({ code: '123456' })
  })

  it('disable MFA hidden when required', async () => {
    mockFetch({
      'GET /api/v1/account': account({ user: { ...user, totp_enabled: true }, mfa_required: true }),
      'GET /api/v1/account/sessions': sessions,
    })
    renderWithSession(<AccountPage />, { path: '/cuenta' })
    expect(await screen.findByText(/Su rol exige la verificación en dos pasos/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Desactivar' })).toBeNull()
  })

  it('disables MFA with password and code when not required', async () => {
    const fetch = mockFetch({
      'GET /api/v1/account': account({ user: { ...user, totp_enabled: true } }),
      'GET /api/v1/account/sessions': sessions,
      'POST /api/v1/account/mfa/disable': () => json(account()),
    })
    renderWithSession(<AccountPage />, { path: '/cuenta' })
    fireEvent.click(await screen.findByRole('button', { name: 'Desactivar' }))
    fireEvent.change(screen.getByLabelText('Contraseña'), { target: { value: 'secreta' } })
    fireEvent.change(screen.getByLabelText('Código de la aplicación'), { target: { value: '654321' } })
    fireEvent.click(screen.getByRole('button', { name: 'Desactivar verificación' }))
    await waitFor(() => expect(calls(fetch, 'POST', '/api/v1/account/mfa/disable')).toHaveLength(1))
    expect(calls(fetch, 'POST', '/api/v1/account/mfa/disable')[0].body).toEqual({ password: 'secreta', code: '654321' })
  })

  it('download data', async () => {
    mockFetch({ 'GET /api/v1/account': account(), 'GET /api/v1/account/sessions': sessions })
    renderWithSession(<AccountPage />, { path: '/cuenta' })
    const link = await screen.findByRole('link', { name: 'Descargar mis datos' })
    expect(link.getAttribute('href')).toBe('/api/v1/account/export')
    expect(link.hasAttribute('download')).toBe(true)
  })
})
