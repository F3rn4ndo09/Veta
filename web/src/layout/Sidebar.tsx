// Collapsible glass sidebar (spec v0.3.0 §7.2): a dark glass column on
// desktop (expanded or icon rail) and a drawer over a veil below 1024 px.
import { X } from 'lucide-react'
import { useEffect, useRef, useState, type RefObject } from 'react'
import { Link, useLocation } from 'react-router'
import { LogoMark, Monogram } from '../components/Loaders'
import { isActive, type NavGroup } from './nav'

const join = (...c: (string | false | undefined)[]) => c.filter(Boolean).join(' ')

function NavList({ groups, rail, onNavigate }: { groups: NavGroup[]; rail: boolean; onNavigate?: () => void }) {
  const { pathname } = useLocation()
  return (
    <nav aria-label="Módulos" className="flex flex-col gap-5 text-sm">
      {groups.map((g) => (
        <div key={g.label || 'inicio'} className="flex flex-col gap-0.5">
          {g.label && (rail
            ? <span aria-hidden="true" className="mx-3 mb-1.5 h-px bg-white/10" />
            : <span className="px-3 pb-1.5 text-[11px] tracking-[0.16em] whitespace-nowrap text-muted uppercase">{g.label}</span>)}
          {g.items.map((item) => {
            const active = isActive(item, pathname)
            const Icon = item.icon
            return (
              <Link
                key={item.path}
                to={item.path}
                onClick={onNavigate}
                aria-current={active ? 'page' : undefined}
                className={join(
                  'nav-link group relative flex min-h-11 items-center gap-3 rounded-md px-3 no-underline',
                  rail && 'justify-center',
                  active ? 'bg-brand text-white hover:text-white' : 'text-nav hover:bg-white/8 hover:text-white',
                )}
              >
                <Icon aria-hidden="true" className="size-[18px] shrink-0" strokeWidth={1.75} />
                <span className={rail ? 'sr-only' : 'truncate'}>{item.label}</span>
                {rail && (
                  <span aria-hidden="true" className="rail-tip glass-3 absolute left-full z-50 ml-3 rounded-md px-2.5 py-1.5 text-xs whitespace-nowrap text-ink">
                    {item.label}
                  </span>
                )}
              </Link>
            )
          })}
        </div>
      ))}
    </nav>
  )
}

/** Desktop column: 264 px expanded, 76 px rail. */
export function DesktopSidebar({ groups, rail }: { groups: NavGroup[]; rail: boolean }) {
  return (
    <aside
      id="menu-lateral"
      aria-label="Menú principal"
      className={join(
        'sidebar glass-nav sticky top-0 z-40 hidden h-dvh shrink-0 flex-col gap-7 py-6 text-light lg:flex',
        // The rail lets its tooltips out; the expanded column scrolls when long.
        rail ? 'w-[76px] overflow-visible px-3' : 'w-[264px] overflow-x-hidden overflow-y-auto px-[22px]',
      )}
    >
      <Link to="/" aria-label="Inicio" className="flex min-h-11 items-center px-2.5 text-light no-underline hover:text-white">
        {rail ? <Monogram animate={false} className="size-7" /> : <LogoMark className="w-40" />}
      </Link>
      <NavList groups={groups} rail={rail} />
    </aside>
  )
}

const EXIT_MS = 150

/**
 * Mobile drawer. Stays mounted (hidden from assistive tech) for the 150 ms
 * exit, then unmounts. Escape and the veil close it; focus returns to the
 * button that opened it.
 */
export function MobileDrawer({ groups, open, onClose, returnFocus }: {
  groups: NavGroup[]
  open: boolean
  onClose: () => void
  returnFocus: RefObject<HTMLButtonElement | null>
}) {
  const [mounted, setMounted] = useState(open)
  const closeRef = useRef<HTMLButtonElement>(null)
  const wasOpen = useRef(open)

  useEffect(() => {
    if (open) {
      setMounted(true)
      wasOpen.current = true
      return
    }
    if (wasOpen.current) {
      wasOpen.current = false
      returnFocus.current?.focus()
    }
    const t = setTimeout(() => setMounted(false), EXIT_MS)
    return () => clearTimeout(t)
  }, [open, returnFocus])

  useEffect(() => {
    if (!open) return
    closeRef.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!mounted) return null
  return (
    <div className="lg:hidden" aria-hidden={open ? undefined : true} inert={!open}>
      <div data-open={open} className="veil fixed inset-0 z-40 bg-black/45" onClick={onClose} />
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Menú principal"
        data-open={open}
        className="drawer glass-nav fixed inset-y-0 left-0 z-50 flex w-[284px] max-w-[85vw] flex-col gap-6 overflow-y-auto px-[22px] py-5 text-light"
      >
        <div className="flex items-center justify-between gap-2">
          <LogoMark className="w-36" />
          <button
            ref={closeRef}
            type="button"
            onClick={onClose}
            aria-label="Cerrar menú"
            className="press inline-flex size-11 items-center justify-center rounded-md text-nav hover:bg-white/8 hover:text-white"
          >
            <X aria-hidden="true" className="size-5" />
          </button>
        </div>
        <NavList groups={groups} rail={false} onNavigate={onClose} />
      </div>
    </div>
  )
}
