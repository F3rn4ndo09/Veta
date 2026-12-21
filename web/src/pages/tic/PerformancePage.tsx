// Gestión TIC › Rendimiento (spec v0.4.0 §8): response times per route
// pattern (never raw URLs) and the latest slow requests, for 1, 7 or 30 days.
import { useEffect, useState } from 'react'
import { api, errorMessage } from '../../api'
import { Skeleton } from '../../components/Loaders'
import { Alert, Card, Empty, PageHeader, TableWrap } from '../../components/ui'
import { TicTabs } from '../SystemTabs'

interface RouteStat {
  method: string
  pattern: string
  count: number
  avg_ms: number
  p95_ms: number
  max_ms: number
  errors: number
  slow: number
}

interface Report {
  period: string
  totals: { count: number; avg_ms: number; slow: number; errors: number }
  routes: RouteStat[]
  slow: { at: string; method: string; pattern: string; ms: number; status: number; request_id: string }[]
}

const PERIODS = [
  { value: '1d', label: '24 horas' },
  { value: '7d', label: '7 días' },
  { value: '30d', label: '30 días' },
]

const num = new Intl.NumberFormat('es-CO')
const when = new Intl.DateTimeFormat('es-CO', { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit', second: '2-digit' })
const ms = (n: number) => `${num.format(n)} ms`

export function PerformancePage() {
  const [period, setPeriod] = useState('1d')
  const [data, setData] = useState<Report | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    setError('')
    api.get<Report>(`/telemetry/performance?period=${period}`)
      .then((r) => live && setData(r))
      .catch((e) => live && setError(errorMessage(e)))
    return () => {
      live = false
    }
  }, [period])

  const stats: [string, string][] = data
    ? [['Solicitudes', num.format(data.totals.count)], ['Promedio', ms(data.totals.avg_ms)], ['Lentas (> 1 s)', num.format(data.totals.slow)], ['Con error 5xx', num.format(data.totals.errors)]]
    : []

  return (
    <>
      <PageHeader eyebrow="Gestión TIC" title="Rendimiento" text="Tiempos de respuesta del servidor por ruta. Se guardan 30 días.">
        <fieldset className="m-0 flex gap-1 rounded-full border border-line p-1">
          <legend className="sr-only">Periodo</legend>
          {PERIODS.map((p) => (
            <label key={p.value} className={'press flex min-h-9 cursor-pointer items-center rounded-full px-3 text-sm ' + (period === p.value ? 'bg-brand-700 text-light' : 'text-sub hover:text-ink')}>
              <input type="radio" name="periodo" value={p.value} checked={period === p.value} onChange={() => setPeriod(p.value)} className="sr-only" />
              {p.label}
            </label>
          ))}
        </fieldset>
      </PageHeader>
      <TicTabs />
      {error && <Alert>{error}</Alert>}
      {!data ? <Card><Skeleton rows={5} /></Card> : (
        <>
          <ul aria-label="Totales del periodo" className="m-0 grid list-none grid-cols-2 gap-4 p-0 lg:grid-cols-4">
            {stats.map(([label, value]) => (
              <li key={label} className="glass-1 flex flex-col gap-1 rounded-2xl p-5">
                <span className="text-xs tracking-[0.12em] text-sub uppercase">{label}</span>
                <span className="font-serif text-3xl text-title">{value}</span>
              </li>
            ))}
          </ul>
          <Card title="Rutas">
            {data.routes.length === 0 ? <Empty>Sin solicitudes en el periodo.</Empty> : (
              <TableWrap>
                <table className="data-table min-w-[820px]">
                  <thead>
                    <tr>
                      <th scope="col">Ruta</th>
                      <th scope="col" className="text-right">Solicitudes</th>
                      <th scope="col" className="text-right">Promedio</th>
                      <th scope="col" className="text-right">p95 aprox.</th>
                      <th scope="col" className="text-right">Máximo</th>
                      <th scope="col" className="text-right">Lentas</th>
                      <th scope="col" className="text-right">Errores</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.routes.map((r) => (
                      <tr key={r.method + r.pattern}>
                        <th scope="row" className="font-mono text-xs font-normal">{r.pattern}</th>
                        <td className="text-right">{num.format(r.count)}</td>
                        <td className="text-right">{ms(r.avg_ms)}</td>
                        <td className="text-right">{r.p95_ms > 1000 ? '> 1 s' : `≤ ${ms(r.p95_ms)}`}</td>
                        <td className={'text-right ' + (r.max_ms > 1000 ? 'text-danger' : '')}>{ms(r.max_ms)}</td>
                        <td className="text-right">{num.format(r.slow)}</td>
                        <td className={'text-right ' + (r.errors > 0 ? 'text-danger' : '')}>{num.format(r.errors)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TableWrap>
            )}
          </Card>
          <Card title="Solicitudes lentas recientes">
            {data.slow.length === 0 ? <Empty>Ninguna solicitud tardó más de 1 segundo.</Empty> : (
              <ul className="m-0 flex list-none flex-col divide-y divide-line p-0">
                {data.slow.map((s, i) => (
                  <li key={i} className="flex flex-wrap gap-x-4 py-2 text-sm">
                    <span className="text-sub">{when.format(new Date(s.at))}</span>
                    <span className="font-mono text-xs">{s.pattern}</span>
                    <span className="text-danger">{ms(s.ms)}</span>
                    <span className="text-sub">HTTP {s.status}</span>
                    {s.request_id && <code className="font-mono text-xs text-sub">{s.request_id}</code>}
                  </li>
                ))}
              </ul>
            )}
          </Card>
        </>
      )}
    </>
  )
}
