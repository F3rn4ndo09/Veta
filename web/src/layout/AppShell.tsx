// Application frame (spec v0.3.0 §7, SIGEBOS layout): collapsible glass
// sidebar, sticky glass header with search, sede and account, the page with
// a staggered entrance, and the version footer.
import { Menu, PanelLeftClose, PanelLeftOpen, Search as SearchIcon } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Outlet, useLocation, useNavigate } from 'react-router'
import { api, type ListResponse } from '../api'
import { useSession } from '../auth/session'
import { ErrorBoundary } from '../components/ErrorBoundary'
import { LogoMark } from '../components/Loaders'
import { TopProgress } from '../components/TopProgress'
import { AccountMenu } from './AccountMenu'
import { NAV, visibleNav } from './nav'
import { NotificationBell } from './NotificationBell'
import { useModules } from './useModules'
import { DesktopSidebar, MobileDrawer } from './Sidebar'
import { useSidebar } from './useSidebar'

interface SedeLite {
  id: string
  code: string
  name: string
}

const SEDE_KEY = 'veta.sede'

/** Sede selector fed by me.sedes (all active sedes when all_sedes). */
function SedePicker() {
  const { me, can } = useSession()
  const [sedes, setSedes] = useState<SedeLite[]>([])
  const [value, setValue] = useState(() => localStorage.getItem(SEDE_KEY) ?? '')

  useEffect(() => {
    if (!can('core.sedes.ver')) return
    api.get<ListResponse<SedeLite>>('/sedes').then((r) => setSedes(r.items)).catch(() => setSedes([]))
  }, [can])

  if (!me) return null
  const allowed = me.all_sedes ? sedes : sedes.filter((s) => me.sedes.includes(s.id))
  // Without core.sedes.ver the names are unknown: show the scoped ids' count.
  const options: { id: string; label: string }[] = sedes.length
    ? allowed.map((s) => ({ id: s.id, label: s.name }))
    : me.sedes.map((id, i) => ({ id, label: `Sede ${i + 1}` }))
  if (me.all_sedes) options.unshift({ id: '', label: 'Todas las sedes' })
  if (options.length === 0) return null
  const current = options.some((o) => o.id === value) ? value : options[0].id

  return (
    <label className="hidden items-center gap-2 text-xs text-sub md:flex">
      <span>Sede</span>
      <select
        value={current}
        onChange={(e) => {
          setValue(e.target.value)
          localStorage.setItem(SEDE_KEY, e.target.value)
        }}
        className="min-h-11 rounded-md border border-field bg-surface/70 px-3 text-[13px] text-ink"
      >
        {options.map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}
      </select>
    </label>
  )
}

/** Header search: phase 0 searches terceros (the only searchable master). */
function Search() {
  const navigate = useNavigate()
  const [q, setQ] = useState('')
  function submit(e: FormEvent) {
    e.preventDefault()
    navigate('/terceros?q=' + encodeURIComponent(q.trim()))
  }
  return (
    <form role="search" onSubmit={submit} className="relative flex max-w-[460px] min-w-0 flex-[1_1_240px]">
      <label htmlFor="global-search" className="sr-only">Buscar</label>
      <SearchIcon aria-hidden="true" className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-sub" />
      <input
        id="global-search"
        type="search"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        placeholder="Buscar tercero por nombre o documento"
        className="min-h-11 w-full rounded-full border border-field bg-surface/70 pr-4 pl-10 text-sm text-ink focus:border-brand"
      />
    </form>
  )
}

export function AppShell() {
  const { me, can } = useSession()
  const { pathname } = useLocation()
  const sidebar = useSidebar()
  const menuButton = useRef<HTMLButtonElement>(null)
  const { disabled } = useModules()
  if (!me) return null
  const groups = visibleNav(NAV, me.permissions, disabled)
  const rail = sidebar.mode === 'rail'

  const toggleLabel = !sidebar.desktop ? 'Abrir menú' : rail ? 'Desplegar menú' : 'Plegar menú'
  const ToggleIcon = !sidebar.desktop ? Menu : rail ? PanelLeftOpen : PanelLeftClose

  return (
    <div className="flex min-h-dvh text-ink">
      <TopProgress />
      <DesktopSidebar groups={groups} rail={rail} />
      <MobileDrawer groups={groups} open={sidebar.drawerOpen} onClose={sidebar.closeDrawer} returnFocus={menuButton} />

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="glass-2 sticky top-0 z-30 flex min-h-16 items-center gap-3 border-x-0 border-t-0 px-3 md:px-6">
          <button
            ref={menuButton}
            type="button"
            onClick={sidebar.toggle}
            aria-controls={sidebar.desktop ? 'menu-lateral' : undefined}
            aria-expanded={sidebar.desktop ? !rail : sidebar.drawerOpen}
            aria-label={toggleLabel}
            title={toggleLabel}
            className="press inline-flex size-11 shrink-0 cursor-pointer items-center justify-center rounded-md text-sub hover:bg-brand/10 hover:text-ink"
          >
            <ToggleIcon aria-hidden="true" className="size-5" strokeWidth={1.75} />
          </button>
          <LogoMark className="hidden w-28 shrink-0 text-title sm:block lg:hidden" />
          {can('core.terceros.ver') && !disabled.has('terceros') ? <Search /> : <span className="flex-1" />}
          <div className="ml-auto flex items-center gap-3">
            <SedePicker />
            <NotificationBell />
            <AccountMenu />
          </div>
        </header>

        <main key={pathname} className="stagger flex min-w-0 flex-1 flex-col gap-7 px-5 pt-7 pb-10 md:px-10">
          <ErrorBoundary resetKey={pathname}>
            <Outlet />
          </ErrorBoundary>
        </main>
        <footer className="px-5 pb-6 text-xs text-sub md:px-10">
          Veta v{__APP_VERSION__} · Supellex Home
        </footer>
      </div>
    </div>
  )
}
