// Test helpers: a fetch stub routed by "METHOD /path" and a renderer with a
// signed-in session holding the given permissions.
import { render } from '@testing-library/react'
import type { ReactNode } from 'react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { vi } from 'vitest'
import { SessionProvider } from './auth/session'

export type Handler = (url: URL, init: RequestInit) => Response | Promise<Response>

export function json(body: unknown, status = 200): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

export function apiError(status: number, code: string, message: string): Response {
  return json({ error: { code, message } }, status)
}

/**
 * Stubs fetch. Keys are "GET /api/v1/x" (query ignored); values are a
 * handler, a Response (answered as a fresh clone each time) or a JSON body
 * answered with 200. Unknown routes answer 404.
 */
export function mockFetch(
  routes: Record<string, Handler | Response | object>,
  permissions: string[] = [],
  scope: { sedes?: string[]; all_sedes?: boolean } = {},
) {
  const all: Record<string, Handler | Response | object> = {
    'GET /api/v1/auth/me': {
      user: { id: 'u1', email: 'a@supellex.co', full_name: 'Ana', totp_enabled: true },
      permissions, sedes: scope.sedes ?? [], all_sedes: scope.all_sedes ?? scope.sedes === undefined, mfa_enrollment_required: false,
    },
    ...routes,
  }
  const fn = vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
    const url = new URL(String(input), 'http://localhost')
    const key = `${init.method ?? 'GET'} ${url.pathname}`
    const h = all[key]
    if (h === undefined) return apiError(404, 'not_found', 'No encontrado: ' + key)
    if (h instanceof Response) return h.clone()
    return typeof h === 'function' ? (h as Handler)(url, init) : json(h)
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

/** Calls of the fetch stub to "METHOD /path", with their parsed URL and body. */
export function calls(fn: ReturnType<typeof mockFetch>, method: string, path: string) {
  return fn.mock.calls
    .map(([input, init]) => ({ url: new URL(String(input), 'http://localhost'), init: init ?? {} }))
    .filter((c) => (c.init.method ?? 'GET') === method && c.url.pathname === path)
    .map((c) => ({ url: c.url, body: typeof c.init.body === 'string' ? JSON.parse(c.init.body) : c.init.body }))
}

export function renderWithSession(ui: ReactNode, { path = '/', route = '*' }: { path?: string; route?: string } = {}) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <SessionProvider>
        <Routes>
          <Route path={route} element={ui} />
        </Routes>
      </SessionProvider>
    </MemoryRouter>,
  )
}
