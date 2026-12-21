import { NavLink } from 'react-router'
import { useSession } from '../auth/session'

// Tabs of the "Catálogo e inventario" section, each shown only with its permission.
const TABS = [
  { label: 'Catálogo', to: '/catalogo', perm: 'operacion.catalogo.ver', end: false },
  { label: 'Existencias', to: '/inventario', perm: 'operacion.inventario.ver', end: true },
  { label: 'Ajustes', to: '/inventario/ajustes', perm: 'operacion.inventario.ver', end: false },
  { label: 'Traslados', to: '/inventario/traslados', perm: 'operacion.inventario.ver', end: false },
  { label: 'Kardex', to: '/inventario/kardex', perm: 'operacion.inventario.ver', end: false },
  { label: 'Saldos iniciales', to: '/inventario/saldos-iniciales', perm: 'operacion.inventario.ajustar', end: false },
  { label: 'Valorización', to: '/inventario/valorizacion', perm: 'operacion.catalogo.costos', end: false },
]

export function SectionTabs() {
  const { can } = useSession()
  const tabs = TABS.filter((t) => can(t.perm))
  if (tabs.length < 2) return null
  return (
    <nav aria-label="Catálogo e inventario" className="-mt-2 overflow-x-auto">
      <ul className="m-0 flex list-none gap-1 border-b border-brand-50 p-0">
        {tabs.map((t) => (
          <li key={t.to}>
            <NavLink
              to={t.to}
              end={t.end}
              className={({ isActive }) =>
                'inline-flex min-h-11 items-center px-3 text-sm whitespace-nowrap no-underline ' +
                (isActive ? 'border-b-2 border-brand font-medium text-brand-700' : 'text-sub hover:text-brand-700')
              }
            >
              {t.label}
            </NavLink>
          </li>
        ))}
      </ul>
    </nav>
  )
}
