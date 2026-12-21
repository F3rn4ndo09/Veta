// Gestión TIC › Respaldos (spec v0.4.0 §9): state of the pgBackRest runs
// recorded by deploy/scripts/backup.sh. Read only.
import { useEffect, useState } from 'react'
import { api, errorMessage } from '../../api'
import { Skeleton } from '../../components/Loaders'
import { Alert, Card, Empty, PageHeader, TableWrap } from '../../components/ui'
import { TicTabs } from '../SystemTabs'

interface Run {
  id: number
  kind: string
  status: 'ok' | 'failed'
  source: string
  label: string
  started_at: string
  finished_at: string
  message: string
}

interface Summary {
  state: 'al_dia' | 'atrasado' | 'sin_datos'
  last_ok: Run | null
  runs: Run[]
}

const when = new Intl.DateTimeFormat('es-CO', { day: 'numeric', month: 'short', year: 'numeric', hour: 'numeric', minute: '2-digit' })
const KIND: Record<string, string> = { full: 'Completo', diff: 'Diferencial', incr: 'Incremental' }
const SOURCE: Record<string, string> = { timer: 'Programado', upgrade: 'Antes de actualizar', manual: 'Manual' }

const STATE = {
  al_dia: { label: 'Al día', text: 'Hay un respaldo correcto de las últimas 26 horas.', tone: 'border-ok/40 bg-ok/10 text-ok' },
  atrasado: { label: 'Atrasado', text: 'No hay un respaldo correcto en las últimas 26 horas. Revise el servicio veta-backup en el servidor.', tone: 'border-danger/40 bg-danger/10 text-danger' },
  sin_datos: { label: 'Sin datos', text: 'Aún no se ha registrado ningún respaldo desde esta versión.', tone: 'border-line bg-surface-2 text-sub' },
}

function minutes(r: Run): string {
  const s = Math.max(0, Math.round((new Date(r.finished_at).getTime() - new Date(r.started_at).getTime()) / 1000))
  return s < 60 ? `${s} s` : `${Math.round(s / 60)} min`
}

export function BackupsPage() {
  const [data, setData] = useState<Summary | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    api.get<Summary>('/backups').then(setData).catch((e) => setError(errorMessage(e)))
  }, [])

  const state = data ? STATE[data.state] : null
  return (
    <>
      <PageHeader eyebrow="Gestión TIC" title="Respaldos" text="Copias de seguridad de la base de datos con pgBackRest: completas los domingos y diferenciales los demás días, a las 2:00." />
      <TicTabs />
      {error && <Alert>{error}</Alert>}
      {!data || !state ? <Card><Skeleton rows={4} /></Card> : (
        <>
          <section aria-label="Estado de los respaldos" className={'flex flex-wrap items-center gap-x-6 gap-y-2 rounded-2xl border p-5 ' + state.tone}>
            <span className="font-serif text-3xl">{state.label}</span>
            <span className="text-sm text-ink">{state.text}</span>
            {data.last_ok && (
              <span className="w-full text-sm text-ink">
                Último correcto: <strong className="font-medium">{when.format(new Date(data.last_ok.finished_at))}</strong> · <code className="font-mono text-xs">{data.last_ok.label}</code>
              </span>
            )}
          </section>
          <Card title="Últimas ejecuciones">
            {data.runs.length === 0 ? <Empty>Sin ejecuciones registradas.</Empty> : (
              <TableWrap>
                <table className="data-table min-w-[760px]">
                  <thead>
                    <tr>
                      <th scope="col">Terminó</th>
                      <th scope="col">Tipo</th>
                      <th scope="col">Resultado</th>
                      <th scope="col">Origen</th>
                      <th scope="col">Duración</th>
                      <th scope="col">Etiqueta</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.runs.map((r) => (
                      <tr key={r.id}>
                        <th scope="row" className="font-normal whitespace-nowrap">{when.format(new Date(r.finished_at))}</th>
                        <td>{KIND[r.kind] ?? r.kind}</td>
                        <td>
                          {r.status === 'ok'
                            ? <span className="text-ok">Correcto</span>
                            : <span className="text-danger" title={r.message}>Falló{r.message ? ` · ${r.message}` : ''}</span>}
                        </td>
                        <td>{SOURCE[r.source] ?? r.source}</td>
                        <td>{minutes(r)}</td>
                        <td><code className="font-mono text-xs">{r.label || '—'}</code></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TableWrap>
            )}
          </Card>
        </>
      )}
    </>
  )
}
