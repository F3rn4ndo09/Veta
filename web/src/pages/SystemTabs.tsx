import { NavLink } from 'react-router'
import { useSession } from '../auth/session'

/** Tabs between the two halves of "Usuarios y roles". */
export function SystemTabs() {
  const { can } = useSession()
  const tab = ({ isActive }: { isActive: boolean }) =>
    'inline-flex min-h-11 items-center border-b-2 px-4 text-sm no-underline ' +
    (isActive ? 'border-brand font-medium text-ink hover:text-ink' : 'border-transparent text-sub hover:text-ink')
  return (
    <nav aria-label="Usuarios y roles" className="flex gap-2 border-b border-line">
      {can('sistema.usuarios.ver') && <NavLink to="/usuarios" className={tab}>Usuarios</NavLink>}
      {can('sistema.roles.ver') && <NavLink to="/roles" className={tab}>Roles y permisos</NavLink>}
    </nav>
  )
}

const TIC_TABS = [
  { to: '/tic/modulos', label: 'Módulos', perms: ['sistema.modulos.editar'] },
  { to: '/tic/configuracion', label: 'Configuración', perms: ['sistema.configuracion.editar', 'servicio.mesa.configurar'] },
  { to: '/tic/errores', label: 'Errores', perms: ['sistema.errores.ver'] },
  { to: '/tic/rendimiento', label: 'Rendimiento', perms: ['sistema.rendimiento.ver'] },
  { to: '/tic/respaldos', label: 'Respaldos', perms: ['sistema.respaldos.ver'] },
]

/** Tabs between the Gestión TIC system pages the user may open. */
export function TicTabs() {
  const { can } = useSession()
  const tabs = TIC_TABS.filter((t) => t.perms.some((p) => can(p)))
  if (tabs.length < 2) return null
  const tab = ({ isActive }: { isActive: boolean }) =>
    'inline-flex min-h-11 items-center border-b-2 px-4 text-sm whitespace-nowrap no-underline ' +
    (isActive ? 'border-brand font-medium text-ink hover:text-ink' : 'border-transparent text-sub hover:text-ink')
  return (
    <nav aria-label="Gestión TIC" className="-mt-2 flex gap-2 overflow-x-auto border-b border-line">
      {tabs.map((t) => <NavLink key={t.to} to={t.to} className={tab}>{t.label}</NavLink>)}
    </nav>
  )
}
