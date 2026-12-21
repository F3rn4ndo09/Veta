import { Link } from 'react-router'
import { useSession } from '../auth/session'
import { PageHeader } from '../components/ui'
import { NAV, visibleNav } from '../layout/nav'
import { useModules } from '../layout/useModules'

/** Phase 0: greeting, date and permission-based quick access. No metrics. */
export function Dashboard() {
  const { me } = useSession()
  const { disabled } = useModules()
  if (!me) return null
  const today = new Intl.DateTimeFormat('es-CO', { weekday: 'long', day: 'numeric', month: 'long' }).format(new Date())
  const firstName = me.user.full_name.trim().split(/\s+/)[0] ?? ''
  const shortcuts = visibleNav(NAV, me.permissions, disabled)
    .flatMap((g) => g.items)
    .filter((i) => i.path !== '/' && i.path !== '/cuenta' && i.path !== '/avisos')

  return (
    <>
      <PageHeader eyebrow={today} title="Panel principal" />
      <p className="m-0 -mt-3 text-base text-sub">Hola, {firstName}.</p>
      {shortcuts.length > 0 ? (
        <section aria-labelledby="accesos" className="flex flex-col gap-4">
          <h2 id="accesos" className="m-0 font-serif text-[22px] font-medium">Accesos rápidos</h2>
          <ul className="m-0 grid list-none grid-cols-1 gap-4 p-0 sm:grid-cols-2 xl:grid-cols-4">
            {shortcuts.map((i) => (
              <li key={i.path}>
                <Link to={i.path} className="lift glass-1 flex h-full min-h-32 flex-col gap-2 rounded-2xl p-5 text-ink no-underline hover:text-ink">
                  <i.icon aria-hidden="true" className="size-5 text-brand-ink" strokeWidth={1.75} />
                  <span className="font-serif text-xl text-title">{i.label}</span>
                  {i.description && <span className="text-[13px] text-sub">{i.description}</span>}
                  <span className="mt-auto text-xs text-brand-ink">Abrir →</span>
                </Link>
              </li>
            ))}
          </ul>
        </section>
      ) : (
        <section className="rounded-2xl glass-1 p-6 text-sm text-sub">
          Su usuario aún no tiene módulos asignados. Pida a un administrador del sistema que le asigne un rol.
        </section>
      )}
    </>
  )
}
