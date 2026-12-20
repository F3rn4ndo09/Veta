import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { calls, json, mockFetch, renderWithSession } from '../testing'
import { IntegrationsPage } from './IntegrationsPage'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const SECRET = 'vt_' + 'A'.repeat(43)
const token = { id: 'k1', name: 'veta-public', prefix: 'vt_AAAAAA', scopes: ['catalog:read'], created_by: 'u1', created_at: '2026-12-20T15:00:00Z', last_used_at: null, revoked_at: null }
const perms = ['sistema.integraciones.ver', 'sistema.integraciones.editar']

describe('IntegrationsPage', () => {
  it('shows an issued token once and never again after closing', async () => {
    let list = { items: [] as object[] }
    const fetch = mockFetch({
      'GET /api/v1/integrations/tokens': () => json(list),
      'POST /api/v1/integrations/tokens': () => ((list = { items: [token] }), json({ token: SECRET, item: token }, 201)),
    }, perms)
    renderWithSession(<IntegrationsPage />)
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Nombre del token'), 'veta-public')
    await user.click(screen.getByRole('button', { name: 'Emitir token' }))
    expect(await screen.findByText(SECRET)).toBeInTheDocument()
    expect(screen.getByText('No se volverá a mostrar. Cópielo ahora y guárdelo en el gestor de contraseñas.')).toBeInTheDocument()
    expect(calls(fetch, 'POST', '/api/v1/integrations/tokens')[0].body).toEqual({ name: 'veta-public', scopes: ['catalog:read'] })
    await user.click(screen.getByRole('button', { name: 'Ya lo guardé, cerrar' }))
    expect(document.body.innerHTML).not.toContain(SECRET)
    cleanup()
    renderWithSession(<IntegrationsPage />)
    expect(await screen.findByText('vt_AAAAAA…')).toBeInTheDocument()
    expect(document.body.innerHTML).not.toContain(SECRET)
  })

  it('asks for confirmation before revoking', async () => {
    const fetch = mockFetch({
      'GET /api/v1/integrations/tokens': { items: [token] },
      'POST /api/v1/integrations/tokens/k1/revoke': json(null, 204),
    }, perms)
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    renderWithSession(<IntegrationsPage />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Revocar token veta-public' }))
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(calls(fetch, 'POST', '/api/v1/integrations/tokens/k1/revoke')).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: 'Revocar token veta-public' }))
    await vi.waitFor(() => expect(calls(fetch, 'POST', '/api/v1/integrations/tokens/k1/revoke')).toHaveLength(1))
  })
})
