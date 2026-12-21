// Disabled modules, shared by every component through a small store: the
// nav hides their items and Gestión TIC › Módulos reloads it after a change.
import { useEffect, useSyncExternalStore } from 'react'
import { api, type ListResponse, type Module } from '../api'

let disabled: ReadonlySet<string> = new Set()
let loaded = false
const listeners = new Set<() => void>()

function subscribe(fn: () => void) {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

/** Fetches the module list; on failure every module stays visible. */
export async function reloadModules(): Promise<void> {
  loaded = true
  try {
    const r = await api.quiet.get<ListResponse<Module>>('/modules')
    disabled = new Set(r.items.filter((m) => !m.enabled).map((m) => m.key))
  } catch {
    disabled = new Set()
  }
  listeners.forEach((l) => l())
}

/** Test hook: forget the loaded state. */
export function resetModules() {
  disabled = new Set()
  loaded = false
}

export function useModules(): { disabled: ReadonlySet<string>; reload: () => Promise<void> } {
  const value = useSyncExternalStore(subscribe, () => disabled)
  useEffect(() => {
    if (!loaded) void reloadModules()
  }, [])
  return { disabled: value, reload: reloadModules }
}
