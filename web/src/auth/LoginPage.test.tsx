import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { LoginPage } from './LoginPage'

function jsonResponse(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function renderLogin() {
  return render(
    <MemoryRouter initialEntries={['/login']}>
      <Routes>
        <Route path="/login" element={<LoginPage onLoggedIn={() => {}} />} />
        <Route path="/mfa" element={<p>Paso de verificación</p>} />
        <Route path="/" element={<p>Inicio</p>} />
      </Routes>
    </MemoryRouter>,
  )
}

async function submit() {
  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Correo electrónico'), 'ana@supellex.co')
  await user.type(screen.getByLabelText('Contraseña'), 'Correct-horse-battery-9')
  await user.click(screen.getByRole('button', { name: 'Ingresar' }))
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('LoginPage', () => {
  it('shows MFA step when mfa_required', async () => {
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse(200, { mfa_required: true, user: { id: '1' } }))
    vi.stubGlobal('fetch', fetchMock)
    renderLogin()
    await submit()
    expect(await screen.findByText('Paso de verificación')).toBeInTheDocument()
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/v1/auth/login')
    expect(init.method).toBe('POST')
    expect(init.credentials).toBe('same-origin')
    expect(JSON.parse(init.body)).toEqual({ email: 'ana@supellex.co', password: 'Correct-horse-battery-9' })
  })

  it('goes home when no second factor is needed', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(jsonResponse(200, { mfa_required: false, user: { id: '1' } })))
    renderLogin()
    await submit()
    expect(await screen.findByText('Inicio')).toBeInTheDocument()
  })

  it('shows the Spanish API message on bad credentials and stays on the form', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(
      jsonResponse(401, { error: { code: 'invalid_credentials', message: 'Correo o contraseña incorrectos' } }),
    ))
    renderLogin()
    await submit()
    expect(await screen.findByRole('alert')).toHaveTextContent('Correo o contraseña incorrectos')
    expect(screen.getByRole('button', { name: 'Ingresar' })).toBeInTheDocument()
  })
})
