import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Link, MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { SessionProvider } from '../auth/session'
import { calls, mockFetch } from '../testing'
import { AppShell } from './AppShell'

/** matchMedia stub: desktop answers the (min-width: 1024px) query. */
function viewport(desktop: boolean) {
  vi.stubGlobal('matchMedia', vi.fn((q: string) => ({
    matches: q.includes('min-width: 1024px') ? desktop : false,
    media: q,
    addEventListener: () => {},
    removeEventListener: () => {},
  })))
}

function renderShell() {
  return render(
    <MemoryRouter initialEntries={['/']}>
      <SessionProvider>
        <Routes>
          <Route element={<AppShell />}>
            <Route path="/" element={<Link to="/sedes">Ir a sedes</Link>} />
            <Route path="*" element={<p>Otra página</p>} />
          </Route>
        </Routes>
      </SessionProvider>
    </MemoryRouter>,
  )
}

const PERMS = ['sistema.usuarios.ver', 'core.sedes.ver']

describe('sidebar', () => {
  beforeEach(() => {
    localStorage.clear()
    delete document.documentElement.dataset.theme
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('folds into a rail on desktop and remembers it', async () => {
    viewport(true)
    mockFetch({}, PERMS)
    const user = userEvent.setup()
    renderShell()
    const toggle = await screen.findByRole('button', { name: 'Plegar menú' })
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    await user.click(toggle)
    expect(screen.getByRole('button', { name: 'Desplegar menú' })).toHaveAttribute('aria-expanded', 'false')
    expect(localStorage.getItem('veta.nav')).toBe('rail')
    // Items keep their accessible names in the rail.
    expect(screen.getByRole('link', { name: 'Usuarios y roles' })).toBeInTheDocument()
  })

  it('treats an unknown stored mode as expanded', async () => {
    viewport(true)
    localStorage.setItem('veta.nav', 'x')
    mockFetch({}, PERMS)
    renderShell()
    expect(await screen.findByRole('button', { name: 'Plegar menú' })).toHaveAttribute('aria-expanded', 'true')
  })

  it('opens a drawer on mobile that Escape closes, returning focus', async () => {
    viewport(false)
    mockFetch({}, PERMS)
    const user = userEvent.setup()
    renderShell()
    const button = await screen.findByRole('button', { name: 'Abrir menú' })
    await user.click(button)
    const drawer = screen.getByRole('dialog', { name: 'Menú principal' })
    expect(drawer).toHaveAttribute('data-open', 'true')
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog', { name: 'Menú principal' })).toBeNull()
    expect(button).toHaveFocus()
  })

  it('closes the drawer when navigating', async () => {
    viewport(false)
    mockFetch({}, PERMS)
    const user = userEvent.setup()
    renderShell()
    await user.click(await screen.findByRole('button', { name: 'Abrir menú' }))
    const drawer = screen.getByRole('dialog', { name: 'Menú principal' })
    await user.click(screen.getAllByRole('link', { name: 'Sedes' }).find((l) => drawer.contains(l))!)
    expect(await screen.findByText('Otra página')).toBeInTheDocument()
    expect(screen.queryByRole('dialog', { name: 'Menú principal' })).toBeNull()
  })
})

describe('account menu', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('switches the theme and signs out', async () => {
    viewport(true)
    const fetch = mockFetch({ 'POST /api/v1/auth/logout': new Response(null, { status: 204 }) }, PERMS)
    const user = userEvent.setup()
    renderShell()
    await user.click(await screen.findByRole('button', { name: /Cuenta de Ana/ }))
    await user.click(screen.getByRole('menuitemradio', { name: 'Oscuro' }))
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(localStorage.getItem('veta.theme')).toBe('dark')
    await user.click(screen.getByRole('button', { name: /Cuenta de Ana/ }))
    await user.click(screen.getByRole('menuitem', { name: 'Cerrar sesión' }))
    await waitFor(() => expect(calls(fetch, 'POST', '/api/v1/auth/logout')).toHaveLength(1))
  })

  it('closes with Escape', async () => {
    viewport(true)
    mockFetch({}, PERMS)
    const user = userEvent.setup()
    renderShell()
    const chip = await screen.findByRole('button', { name: /Cuenta de Ana/ })
    await user.click(chip)
    expect(screen.getByRole('menu')).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('menu')).toBeNull()
    expect(chip).toHaveFocus()
  })
})
