// Light / dark / system theme (spec v0.3.0 §5.1). The choice lives in
// localStorage ("veta.theme"); the resolved theme goes to <html data-theme>,
// which switches the CSS tokens in styles.css.
import { useCallback, useEffect, useSyncExternalStore } from 'react'

export type ThemeChoice = 'system' | 'light' | 'dark'
type Resolved = 'light' | 'dark'

const KEY = 'veta.theme'
const QUERY = '(prefers-color-scheme: dark)'
const listeners = new Set<() => void>()

function readChoice(): ThemeChoice {
  let v: string | null = null
  try {
    v = localStorage.getItem(KEY)
  } catch {
    v = null
  }
  return v === 'light' || v === 'dark' || v === 'system' ? v : 'system'
}

function systemDark(): boolean {
  return typeof matchMedia === 'function' && matchMedia(QUERY).matches
}

function resolve(choice: ThemeChoice): Resolved {
  if (choice === 'system') return systemDark() ? 'dark' : 'light'
  return choice
}

function apply(resolved: Resolved): void {
  document.documentElement.dataset.theme = resolved
}

/** Sets data-theme from the stored choice; call before the first render to avoid a flash. */
export function applyStoredTheme(): void {
  apply(resolve(readChoice()))
}

function notify() {
  listeners.forEach((l) => l())
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => listeners.delete(l)
}

export function useTheme(): { choice: ThemeChoice; resolved: Resolved; setChoice: (c: ThemeChoice) => void } {
  const choice = useSyncExternalStore(subscribe, readChoice, () => 'system' as ThemeChoice)
  const resolved = useSyncExternalStore(subscribe, () => resolve(readChoice()), () => 'light' as Resolved)

  useEffect(() => {
    apply(resolved)
  }, [resolved])

  // While on "system", follow the operating system without a reload.
  useEffect(() => {
    if (typeof matchMedia !== 'function') return
    const mql = matchMedia(QUERY)
    const onChange = () => notify()
    mql.addEventListener('change', onChange)
    return () => mql.removeEventListener('change', onChange)
  }, [])

  const setChoice = useCallback((c: ThemeChoice) => {
    try {
      localStorage.setItem(KEY, c)
    } catch {
      // Storage may be unavailable (private mode): the choice lasts this page.
    }
    apply(resolve(c))
    notify()
  }, [])

  return { choice, resolved, setChoice }
}
