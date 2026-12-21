import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, configureApi } from './api'

function reply(status: number, body: unknown) {
  return vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

afterEach(() => vi.unstubAllGlobals())

describe('api error routing', () => {
  const setup = (status: number, code: string) => {
    const onUnauthenticated = vi.fn()
    const onMfaEnrollment = vi.fn()
    configureApi({ onUnauthenticated, onMfaEnrollment })
    vi.stubGlobal('fetch', reply(status, { error: { code, message: 'Mensaje del servidor' } }))
    return { onUnauthenticated, onMfaEnrollment }
  }

  it('keeps the user on the form for 401 invalid_code', async () => {
    const h = setup(401, 'invalid_code')
    await expect(api.post('/auth/mfa/verify', { code: '1' })).rejects.toMatchObject({ status: 401, code: 'invalid_code', message: 'Mensaje del servidor' })
    expect(h.onUnauthenticated).not.toHaveBeenCalled()
  })

  it('sends any other 401 to login', async () => {
    const h = setup(401, 'unauthenticated')
    await expect(api.get('/users')).rejects.toBeInstanceOf(ApiError)
    expect(h.onUnauthenticated).toHaveBeenCalledOnce()
  })

  it('sends 403 mfa_enrollment_required to enrolment', async () => {
    const h = setup(403, 'mfa_enrollment_required')
    await expect(api.get('/sedes')).rejects.toMatchObject({ code: 'mfa_enrollment_required' })
    expect(h.onMfaEnrollment).toHaveBeenCalledOnce()
    expect(h.onUnauthenticated).not.toHaveBeenCalled()
  })

  it('surfaces other 403s with the Spanish message', async () => {
    const h = setup(403, 'insufficient_privilege')
    await expect(api.put('/roles/x/permissions', { permissions: [] })).rejects.toMatchObject({ status: 403, message: 'Mensaje del servidor' })
    expect(h.onMfaEnrollment).not.toHaveBeenCalled()
    expect(h.onUnauthenticated).not.toHaveBeenCalled()
  })

  it('sends same-origin credentials and JSON bodies', async () => {
    const f = reply(200, { ok: true })
    vi.stubGlobal('fetch', f)
    await api.patch('/sedes/1', { name: 'X' })
    const [url, init] = f.mock.calls[0]
    expect(url).toBe('/api/v1/sedes/1')
    expect(init).toMatchObject({ method: 'PATCH', credentials: 'same-origin', body: '{"name":"X"}' })
  })
})
