import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ChangePasswordPage } from './ChangePasswordPage'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

async function fill(current: string, next: string, repeat: string) {
  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Contraseña actual'), current)
  await user.type(screen.getByLabelText('Contraseña nueva'), next)
  await user.type(screen.getByLabelText('Repita la contraseña nueva'), repeat)
  await user.click(screen.getByRole('button', { name: 'Cambiar contraseña' }))
}

describe('ChangePasswordPage', () => {
  it('posts current and new password and confirms', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetchMock)
    render(<ChangePasswordPage />)
    await fill('Vieja-Clave-2026!', 'Nueva-Clave-2027!', 'Nueva-Clave-2027!')
    expect(await screen.findByText(/Contraseña cambiada/)).toBeInTheDocument()
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/v1/auth/password')
    expect(JSON.parse(init.body)).toEqual({ current_password: 'Vieja-Clave-2026!', new_password: 'Nueva-Clave-2027!' })
  })

  it('refuses mismatched confirmation without calling the API', async () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    render(<ChangePasswordPage />)
    await fill('Vieja-Clave-2026!', 'Nueva-Clave-2027!', 'Otra-Clave-2027!')
    expect(await screen.findByText('Las contraseñas nuevas no coinciden.')).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('shows the server message for a wrong current password', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(
      JSON.stringify({ error: { code: 'invalid_current_password', message: 'La contraseña actual es incorrecta' } }),
      { status: 400, headers: { 'Content-Type': 'application/json' } },
    )))
    render(<ChangePasswordPage />)
    await fill('mala', 'Nueva-Clave-2027!', 'Nueva-Clave-2027!')
    expect(await screen.findByText('La contraseña actual es incorrecta')).toBeInTheDocument()
  })
})
