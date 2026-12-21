import { useEffect, useState, type FormEvent } from 'react'
import { Link, Outlet, useLocation, useNavigate } from 'react-router'
import { api, type ListResponse } from '../api'
import { useSession } from '../auth/session'
import { Brand } from '../components/Brand'
import { Button } from '../components/ui'
import { isActive, NAV, visibleNav } from './nav'

interface SedeLite {
  id: string
  code: string
  name: string
}

const SEDE_KEY = 'veta.sede'

function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  const s = (parts[0]?.[0] ?? '') + (parts.length > 1 ? parts[parts.length - 1][0] : '')
  return s.toUpperCase() || '?'
}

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
    <label className="flex items-center gap-2 text-xs text-sub">
      <span>Sede</span>
      <select
        value={current}
        onChange={(e) => {
          setValue(e.target.value)
          localStorage.setItem(SEDE_KEY, e.target.value)
        }}
        className="min-h-11 rounded-md border border-brand-50 bg-white px-3 text-[13px] text-brand-700"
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
    <form role="search" onSubmit={submit} className="flex max-w-[520px] flex-[1_1_320px] flex-col gap-1">
      <label htmlFor="global-search" className="text-xs text-sub">Buscar</label>
      <input
        id="global-search"
        type="search"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        placeholder="Tercero por nombre o documento"
        className="min-h-11 rounded-md border border-brand-50 bg-white px-3.5 text-sm text-ink focus:border-brand"
      />
    </form>
  )
}

export function AppShell() {
  const { me, can, logout } = useSession()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  if (!me) return null
  const groups = visibleNav(NAV, me.permissions)

  return (
    <div className="flex min-h-screen flex-col bg-soft text-ink md:flex-row">
      <aside className="flex shrink-0 flex-col gap-6 bg-dark px-[22px] py-6 text-light md:w-[264px] md:gap-7 md:py-8">
        <Brand className="px-2.5" />
        <nav aria-label="Módulos" className="flex flex-col gap-5 text-sm md:gap-[22px]">
          {groups.map((g) => (
            <div key={g.label || 'inicio'} className="flex flex-col gap-0.5">
              {g.label && <span className="px-3 pb-1.5 text-[11px] tracking-[0.16em] text-muted uppercase">{g.label}</span>}
              {g.items.map((item) => {
                const active = isActive(item, pathname)
                return (
                  <Link
                    key={item.path}
                    to={item.path}
                    aria-current={active ? 'page' : undefined}
                    className={
                      'flex min-h-11 items-center rounded-md px-3 no-underline ' +
                      (active ? 'bg-brand text-white hover:text-white' : 'text-nav hover:text-white')
                    }
                  >
                    {item.label}
                  </Link>
                )
              })}
            </div>
          ))}
        </nav>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col gap-7 px-5 pt-6 pb-12 md:px-10 md:pt-7">
        <header className="flex flex-wrap items-end justify-between gap-4">
          {can('core.terceros.ver') ? <Search /> : <span />}
          <div className="flex flex-wrap items-center gap-3">
            <SedePicker />
            <span
              aria-label={`Usuario: ${me.user.full_name}`}
              title={me.user.full_name}
              className="flex size-11 items-center justify-center rounded-full bg-brand-700 text-sm text-light"
            >
              {initials(me.user.full_name)}
            </span>
            <Link
              to="/cuenta/contrasena"
              className="inline-flex min-h-11 items-center rounded-md px-2 text-[13px] text-brand-700 underline-offset-4 hover:underline"
            >
              Cambiar contraseña
            </Link>
            <Button
              onClick={async () => {
                await logout()
                navigate('/login', { replace: true })
              }}
            >
              Salir
            </Button>
          </div>
        </header>
        <main className="flex min-w-0 flex-col gap-7">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
