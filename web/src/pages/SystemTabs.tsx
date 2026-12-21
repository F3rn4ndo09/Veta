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
