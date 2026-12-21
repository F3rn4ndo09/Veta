// Gestión TIC › Errores del sistema (spec v0.4.0 §8): server panics and 5xx,
// browser errors and background job failures, grouped. Resolving one moves
// it to «Resueltos»; it reopens by itself if it happens again.
import { useCallback, useEffect, useState } from 'react'
import { api, errorMessage } from '../../api'
import { Skeleton } from '../../components/Loaders'
import { Alert, Button, Card, Empty, PageHeader, SelectField } from '../../components/ui'
import { TicTabs } from '../SystemTabs'

interface ErrorItem {
  fingerprint: string
  source: 'server' | 'browser' | 'worker'
  message: string
  detail: string
  path: string
  first_seen: string
  last_seen: string
  count: number
  last_request_id: string
  resolved_at: string | null
}

const when = new Intl.DateTimeFormat('es-CO', { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })
const SOURCE: Record<string, string> = { server: 'Servidor', browser: 'Navegador', worker: 'Tarea programada' }

export function ErrorsPage() {
  const [status, setStatus] = useState<'open' | 'resolved'>('open')
  const [source, setSource] = useState('')
  const [data, setData] = useState<{ items: ErrorItem[]; open: number; dropped: number } | null>(null)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    setError('')
    try {
      setData(await api.get<{ items: ErrorItem[]; open: number; dropped: number }>(`/telemetry/errors?status=${status}${source ? '&source=' + source : ''}`))
    } catch (e) {
      setError(errorMessage(e))
    }
  }, [status, source])

  useEffect(() => {
    void load()
  }, [load])

  async function resolve(fp: string) {
    setError('')
    try {
      await api.post(`/telemetry/errors/${fp}/resolve`)
      setData((d) => (d ? { ...d, open: Math.max(0, d.open - 1), items: d.items.filter((i) => i.fingerprint !== fp) } : d))
    } catch (e) {
      setError(errorMessage(e))
    }
  }

  return (
    <>
      <PageHeader eyebrow="Gestión TIC" title="Errores del sistema" text="Fallas agrupadas por tipo. Un error resuelto vuelve a abrirse si ocurre de nuevo." />
      <TicTabs />
      {error && <Alert>{error}</Alert>}
      {data && data.dropped > 0 && <Alert tone="info">Se descartaron {data.dropped} reportes por exceso de volumen desde el último reinicio.</Alert>}
      <Card
        title={data ? (data.open === 1 ? '1 error abierto' : `${data.open} errores abiertos`) : undefined}
        actions={
          <div className="flex flex-wrap gap-3">
            <SelectField label="Estado" value={status} onChange={(e) => setStatus(e.target.value as 'open' | 'resolved')} className="w-36">
              <option value="open">Abiertos</option>
              <option value="resolved">Resueltos</option>
            </SelectField>
            <SelectField label="Origen" value={source} onChange={(e) => setSource(e.target.value)} className="w-44">
              <option value="">Todos</option>
              <option value="server">Servidor</option>
              <option value="browser">Navegador</option>
              <option value="worker">Tarea programada</option>
            </SelectField>
          </div>
        }
      >
        {!data ? <Skeleton rows={4} /> : data.items.length === 0 ? (
          <Empty>{status === 'open' ? 'No hay errores abiertos.' : 'No hay errores resueltos.'}</Empty>
        ) : (
          <ul className="m-0 flex list-none flex-col divide-y divide-line p-0">
            {data.items.map((e) => (
              <li key={e.fingerprint} className="flex flex-col gap-2 py-4">
                <div className="flex flex-wrap items-start gap-3">
                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <span className="font-mono text-sm break-words text-ink">{e.message}</span>
                    <span className="flex flex-wrap gap-x-3 text-xs text-sub">
                      <span>{SOURCE[e.source] ?? e.source}</span>
                      {e.path && <span className="font-mono">{e.path}</span>}
                      <span>{e.count === 1 ? '1 vez' : `${e.count} veces`}</span>
                      <span>Última: {when.format(new Date(e.last_seen))}</span>
                      <span>Primera: {when.format(new Date(e.first_seen))}</span>
                      {e.last_request_id && <span>Solicitud <code className="font-mono">{e.last_request_id}</code></span>}
                    </span>
                  </div>
                  {!e.resolved_at && <Button onClick={() => resolve(e.fingerprint)}>Marcar resuelto</Button>}
                </div>
                {e.detail && (
                  <details>
                    <summary className="cursor-pointer text-xs text-brand-ink">Detalle técnico</summary>
                    <pre className="mt-2 max-h-72 overflow-auto rounded-md bg-surface-2 p-3 text-xs whitespace-pre-wrap text-ink">{e.detail}</pre>
                  </details>
                )}
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  )
}
