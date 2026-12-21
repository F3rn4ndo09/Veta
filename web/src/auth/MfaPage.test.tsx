import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { MfaEnrollPage, MfaVerifyPage } from './MfaPage'
import { SessionProvider } from './session'

function json(status: number, body: unknown) {
  return new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const ME = {
  user: { id: 'u1', email: 'ana@supellex.co', full_name: 'Ana', totp_enabled: false },
  permissions: [], sedes: [], all_sedes: false, mfa_enrollment_required: true,
}

function mockFetch(me: 'pending' | 'enrolling') {
  const fn = vi.fn(async (url: string) => {
    if (url === '/api/v1/auth/me') return me === 'pending' ? json(401, { error: { code: 'unauthenticated', message: 'No autenticado' } }) : json(200, ME)
    if (url === '/api/v1/auth/logout') return json(204, null)
    if (url === '/api/v1/auth/mfa/enroll') return json(200, { secret_uri: 'otpauth://totp/Veta%20Supellex:ana@supellex.co?secret=JBSWY3DPEHPK3PXP&issuer=Veta%20Supellex' })
    return json(404, { error: { code: 'not_found', message: 'x' } })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <SessionProvider>
        <Routes>
          <Route path="/mfa" element={<MfaVerifyPage onDone={() => {}} />} />
          <Route path="/mfa/enroll" element={<MfaEnrollPage onDone={() => {}} />} />
          <Route path="/login" element={<p>Pantalla de ingreso</p>} />
        </Routes>
      </SessionProvider>
    </MemoryRouter>,
  )
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('logout from the second-factor pages', () => {
  it.each([
    ['verify', '/mfa', 'pending' as const],
    ['forced enrolment', '/mfa/enroll', 'enrolling' as const],
  ])('%s page has a working "Cerrar sesión"', async (_name, path, me) => {
    const fetchMock = mockFetch(me)
    renderAt(path)
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Cerrar sesión' }))
    expect(await screen.findByText('Pantalla de ingreso')).toBeInTheDocument()
    const logout = fetchMock.mock.calls.find(([url]) => url === '/api/v1/auth/logout') as unknown as [string, RequestInit] | undefined
    expect(logout?.[1].method).toBe('POST')
  })
})
