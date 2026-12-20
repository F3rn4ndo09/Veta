import { useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage } from '../../api'
import { Alert, Button, Card, PageHeader, TextField } from '../../components/ui'
import { SectionTabs } from '../SectionTabs'

interface Report {
  lines: number
  applied: number
  errors: string[]
  error?: { code: string; message: string }
}

const plural = (n: number, one: string, many: string) => (n === 1 ? one : many)

/**
 * Opening stock from a CSV (sku,bodega,cantidad,costo_unitario). The file
 * is first checked with dry_run and its report shown line by line; only a
 * clean file can be confirmed. The server applies all lines or none.
 */
export function InitialBalancesPage() {
  const [file, setFile] = useState<File | null>(null)
  const [fileKey, setFileKey] = useState(0)
  const [report, setReport] = useState<Report | null>(null)
  const [done, setDone] = useState<number | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function send(dryRun: boolean): Promise<Report | null> {
    if (!file) return null
    try {
      return await api.upload<Report>('/inventory/initial-balances' + (dryRun ? '?dry_run=true' : ''), file)
    } catch (e) {
      const body = e instanceof ApiError ? (e.data as Report | null) : null
      if (body && Array.isArray(body.errors)) return { ...body, lines: body.lines ?? 0 }
      setError(errorMessage(e))
      return null
    }
  }

  async function check(e: FormEvent) {
    e.preventDefault()
    setError(null)
    setReport(null)
    setDone(null)
    if (!file) {
      setError('Elija el archivo CSV.')
      return
    }
    setBusy(true)
    setReport(await send(true))
    setBusy(false)
  }

  async function confirm() {
    setError(null)
    setBusy(true)
    const r = await send(false)
    setBusy(false)
    if (!r) return
    if (r.errors.length > 0 || r.error) {
      setReport(r)
      return
    }
    setDone(r.applied)
    setReport(null)
    setFile(null)
    setFileKey((k) => k + 1)
  }

  const ok = report !== null && !report.error && report.errors.length === 0 && report.lines > 0

  return (
    <div className="flex flex-col gap-6">
      <PageHeader eyebrow="Operación" title="Saldos iniciales" />
      <SectionTabs />
      <Card>
        <p className="m-0 text-sm">
          Suba un CSV con el encabezado <code className="font-mono text-xs">sku,bodega,cantidad,costo_unitario</code>, una línea por SKU y bodega.
          Cantidades y costos con punto decimal y sin separador de miles. Si una sola línea tiene error, no se carga ninguna.
        </p>
        <form onSubmit={check} noValidate className="flex flex-wrap items-end gap-4">
          <TextField key={fileKey} label="Archivo CSV" type="file" accept=".csv,text/csv"
            onChange={(e) => (setFile(e.target.files?.[0] ?? null), setReport(null), setDone(null))} />
          <Button type="submit" disabled={busy}>Revisar archivo</Button>
        </form>
        {error && <Alert>{error}</Alert>}
        {done !== null && <Alert tone="success">{done === 1 ? 'Se cargó 1 línea de saldo inicial.' : `Se cargaron ${done} líneas de saldo inicial.`}</Alert>}
        {report && !ok && (
          <div className="flex flex-col gap-2">
            <Alert>{report.error?.message ?? 'El archivo tiene errores; no se aplicó ninguna línea'}</Alert>
            <ul className="m-0 flex flex-col gap-1 pl-5 text-sm">
              {report.errors.map((m) => <li key={m}>{m}</li>)}
            </ul>
          </div>
        )}
        {ok && (
          <div className="flex flex-col gap-3">
            <Alert tone="info">
              El archivo está correcto: {report.lines} {plural(report.lines, 'línea lista', 'líneas listas')} para cargar.
            </Alert>
            <div>
              <Button variant="primary" disabled={busy} onClick={confirm}>
                Confirmar carga de {report.lines} {plural(report.lines, 'línea', 'líneas')}
              </Button>
            </div>
          </div>
        )}
      </Card>
    </div>
  )
}
