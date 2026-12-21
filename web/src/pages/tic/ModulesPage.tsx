// Gestión TIC › Módulos (spec v0.4.0 §7): switch the optional modules off
// for the whole company. Their routes answer 403 and their menu items hide.
import { useEffect, useState } from 'react'
import { api, errorMessage, type ListResponse, type Module } from '../../api'
import { Skeleton } from '../../components/Loaders'
import { Alert, Card, PageHeader } from '../../components/ui'
import { useModules } from '../../layout/useModules'
import { TicTabs } from '../SystemTabs'

export function ModulesPage() {
  const { reload } = useModules()
  const [items, setItems] = useState<Module[] | null>(null)
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    api.get<ListResponse<Module>>('/modules').then((r) => setItems(r.items)).catch((e) => setError(errorMessage(e)))
  }, [])

  async function toggle(m: Module) {
    setError('')
    setBusy(m.key)
    try {
      const r = await api.put<ListResponse<Module>>(`/modules/${m.key}`, { enabled: !m.enabled })
      setItems(r.items)
      await reload()
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy('')
    }
  }

  return (
    <>
      <PageHeader eyebrow="Gestión TIC" title="Módulos" text="Desactive un módulo para ocultarlo del menú y bloquear su uso a todos. Los datos se conservan." />
      <TicTabs />
      {error && <Alert>{error}</Alert>}
      <Card>
        {!items ? <Skeleton rows={3} /> : (
          <ul className="m-0 flex list-none flex-col divide-y divide-line p-0">
            {items.map((m) => (
              <li key={m.key} className="flex items-center gap-4 py-4">
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span id={`mod-${m.key}`} className="text-sm font-medium text-ink">{m.label}</span>
                  <span className="text-[13px] text-sub">{m.description}</span>
                </div>
                <span className="text-xs text-sub">{m.enabled ? 'Activo' : 'Inactivo'}</span>
                <button
                  type="button"
                  role="switch"
                  aria-checked={m.enabled}
                  aria-labelledby={`mod-${m.key}`}
                  disabled={busy === m.key}
                  onClick={() => toggle(m)}
                  className={'press relative inline-flex h-7 w-12 shrink-0 cursor-pointer items-center rounded-full transition-colors disabled:opacity-60 ' + (m.enabled ? 'bg-brand-700' : 'bg-surface-2 ring-1 ring-line')}
                >
                  <span aria-hidden="true" className={'inline-block size-5 rounded-full bg-white shadow transition-transform ' + (m.enabled ? 'translate-x-6' : 'translate-x-1')} />
                </button>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  )
}
