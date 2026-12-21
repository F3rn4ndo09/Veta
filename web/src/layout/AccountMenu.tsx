// Account menu in the header (SIGEBOS layout, spec v0.3.0 §7.1): password,
// theme and sign-out. Escape and an outside click close it; focus returns to
// the chip.
import { ChevronDown, KeyRound, LogOut, Monitor, Moon, Sun } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { useSession } from '../auth/session'
import { type ThemeChoice, useTheme } from './theme'

function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  const s = (parts[0]?.[0] ?? '') + (parts.length > 1 ? parts[parts.length - 1][0] : '')
  return s.toUpperCase() || '?'
}

const THEMES: { value: ThemeChoice; label: string; icon: typeof Sun }[] = [
  { value: 'system', label: 'Sistema', icon: Monitor },
  { value: 'light', label: 'Claro', icon: Sun },
  { value: 'dark', label: 'Oscuro', icon: Moon },
]

const item = 'press flex min-h-11 w-full cursor-pointer items-center gap-3 rounded-md px-3 text-left text-sm text-ink no-underline hover:bg-brand/10 hover:text-ink'

export function AccountMenu() {
  const { me, logout } = useSession()
  const { choice, setChoice } = useTheme()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const chip = useRef<HTMLButtonElement>(null)
  const box = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        chip.current?.focus()
      }
    }
    const onDown = (e: MouseEvent) => {
      if (box.current && !box.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('mousedown', onDown)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('mousedown', onDown)
    }
  }, [open])

  if (!me) return null
  const name = me.user.full_name

  return (
    <div ref={box} className="relative">
      <button
        ref={chip}
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls="menu-cuenta"
        aria-label={`Cuenta de ${name}`}
        onClick={() => setOpen((o) => !o)}
        className="press flex min-h-11 cursor-pointer items-center gap-2.5 rounded-full py-1 pr-2.5 pl-1 text-ink hover:bg-brand/10"
      >
        <span aria-hidden="true" className="flex size-9 items-center justify-center rounded-full bg-brand-700 text-[13px] text-light">
          {initials(name)}
        </span>
        <span className="hidden max-w-40 truncate text-[13px] sm:inline">{name}</span>
        <ChevronDown aria-hidden="true" className="size-4 text-sub" />
      </button>
      {open && (
        <div id="menu-cuenta" role="menu" aria-label="Cuenta" className="pop glass-3 absolute top-full right-0 z-50 mt-2 flex w-64 flex-col gap-1 rounded-xl p-2">
          <div className="px-3 pt-1.5 pb-2">
            <p className="m-0 truncate text-sm font-medium text-title">{name}</p>
            <p className="m-0 truncate text-xs text-sub">{me.user.email}</p>
          </div>
          <button
            type="button"
            role="menuitem"
            className={item}
            onClick={() => {
              setOpen(false)
              navigate('/cuenta/contrasena')
            }}
          >
            <KeyRound aria-hidden="true" className="size-4 text-sub" /> Cambiar contraseña
          </button>
          <div role="group" aria-label="Tema" className="mt-1 border-t border-line pt-2">
            <p className="m-0 px-3 pb-1 text-[11px] tracking-[0.16em] text-sub uppercase">Tema</p>
            {THEMES.map((t) => (
              <button
                key={t.value}
                type="button"
                role="menuitemradio"
                aria-checked={choice === t.value}
                className={item + (choice === t.value ? ' font-medium text-brand-ink' : '')}
                onClick={() => {
                  setChoice(t.value)
                  setOpen(false)
                  chip.current?.focus()
                }}
              >
                <t.icon aria-hidden="true" className="size-4 text-sub" /> {t.label}
              </button>
            ))}
          </div>
          <div className="mt-1 border-t border-line pt-1">
            <button
              type="button"
              role="menuitem"
              className={item}
              onClick={async () => {
                setOpen(false)
                await logout()
                navigate('/login', { replace: true })
              }}
            >
              <LogOut aria-hidden="true" className="size-4 text-sub" /> Cerrar sesión
            </button>
          </div>
        </div>
      )}
    </div>
  )
}
