// Sidebar state (spec v0.3.0 §7.2). Desktop (>= 1024 px): expanded or rail,
// remembered in localStorage ("veta.nav"). Below that: a drawer that closes
// on navigation.
import { useCallback, useEffect, useState, useSyncExternalStore } from 'react'
import { useLocation } from 'react-router'

export type SidebarMode = 'expanded' | 'rail'

const KEY = 'veta.nav'
const DESKTOP = '(min-width: 1024px)'

function readMode(): SidebarMode {
  try {
    return localStorage.getItem(KEY) === 'rail' ? 'rail' : 'expanded'
  } catch {
    return 'expanded'
  }
}

function subscribeDesktop(cb: () => void) {
  if (typeof matchMedia !== 'function') return () => {}
  const mql = matchMedia(DESKTOP)
  mql.addEventListener('change', cb)
  return () => mql.removeEventListener('change', cb)
}

const isDesktopNow = () => typeof matchMedia === 'function' && matchMedia(DESKTOP).matches

export function useSidebar() {
  const desktop = useSyncExternalStore(subscribeDesktop, isDesktopNow, () => true)
  const [mode, setMode] = useState<SidebarMode>(readMode)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const { pathname } = useLocation()

  // Navigating closes the drawer.
  useEffect(() => {
    setDrawerOpen(false)
  }, [pathname])

  // Growing into desktop closes it too: the column takes over.
  useEffect(() => {
    if (desktop) setDrawerOpen(false)
  }, [desktop])

  const toggle = useCallback(() => {
    if (!isDesktopNow()) {
      setDrawerOpen(true)
      return
    }
    setMode((m) => {
      const next: SidebarMode = m === 'rail' ? 'expanded' : 'rail'
      try {
        localStorage.setItem(KEY, next)
      } catch {
        // Unavailable storage: the choice lasts this page.
      }
      return next
    })
  }, [])

  return {
    desktop,
    mode,
    toggle,
    drawerOpen,
    openDrawer: useCallback(() => setDrawerOpen(true), []),
    closeDrawer: useCallback(() => setDrawerOpen(false), []),
  }
}
