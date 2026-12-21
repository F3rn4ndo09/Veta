import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage, type ListResponse } from '../api'
import { useSession } from '../auth/session'
import { Alert, Badge, Button, Card, Empty, fieldError, PageHeader, TableWrap, TextField } from '../components/ui'
import { formatDateTime } from './inventory/types'
import { Skeleton } from '../components/Loaders'

interface ApiToken {
  id: string
  name: string
  prefix: string
  scopes: string[]
  created_by: string | null
  created_at: string
  last_used_at: string | null
  revoked_at: string | null
}

const SCOPE_LABELS: Record<string, string> = { 'catalog:read': 'Leer el catálogo publicado' }

/** Shows a just-issued token's text. It lives only in this component's state: closing drops it for good. */
function IssuedToken({ text, onClose }: { text: string; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }
  return (
    <div role="dialog" aria-modal="false" aria-labelledby="issued-title" className="flex flex-col gap-3 rounded-md border border-brand p-4">
      <h3 id="issued-title" className="m-0 text-base font-medium">Token emitido</h3>
      <code className="block overflow-x-auto rounded bg-brand-50 p-3 font-mono text-sm break-all">{text}</code>
      <Alert tone="info">No se volverá a mostrar. Cópielo ahora y guárdelo en el gestor de contraseñas.</Alert>
      <div className="flex flex-wrap gap-2">
        <Button onClick={copy}>{copied ? 'Copiado' : 'Copiar'}</Button>
        <Button variant="primary" onClick={onClose}>Ya lo guardé, cerrar</Button>
      </div>
    </div>
  )
}

/**
 * Service tokens for integrations such as veta-public. The server keeps only
 * a hash: the text is shown once, right after issuing, and never again.
 */
export function IntegrationsPage() {
  const { can } = useSession()
  const editable = can('sistema.integraciones.editar')
  const [items, setItems] = useState<ApiToken[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [name, setName] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [issued, setIssued] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api.get<ListResponse<ApiToken>>('/integrations/tokens').then((r) => setItems(r.items), (e) => setError(errorMessage(e)))
  }, [])
  useEffect(load, [load])

  async function issue(e: FormEvent) {
    e.preventDefault()
    setErr(null)
    setBusy(true)
    try {
      const r = await api.post<{ token: string; item: ApiToken }>('/integrations/tokens', { name: name.trim(), scopes: ['catalog:read'] })
      setIssued(r.token)
      setName('')
      load()
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, 'unknown', errorMessage(e)))
    } finally {
      setBusy(false)
    }
  }

  async function revoke(t: ApiToken) {
    if (!window.confirm(`¿Revocar el token "${t.name}"? Lo que lo use dejará de funcionar de inmediato.`)) return
    setError(null)
    try {
      await api.post(`/integrations/tokens/${t.id}/revoke`)
      load()
    } catch (e) {
      setError(errorMessage(e))
    }
  }

  return (
    <>
      <PageHeader eyebrow="Gestión TIC" title="Integraciones" />
      {error && <Alert>{error}</Alert>}
      {editable && (
        <Card title="Emitir token de servicio">
          {issued ? (
            <IssuedToken text={issued} onClose={() => setIssued(null)} />
          ) : (
            <form onSubmit={issue} noValidate className="flex flex-col gap-4">
              {err && !['name', 'scopes'].includes(err.code) && <Alert>{err.message}</Alert>}
              <p className="m-0 text-sm text-sub">El token permite a veta-public leer el catálogo publicado. No da acceso a costos, existencias ni datos de clientes.</p>
              <div className="flex flex-wrap items-end gap-4">
                <TextField label="Nombre del token" hint="Para reconocerlo, ej.: veta-public" value={name} onChange={(e) => setName(e.target.value)}
                  error={fieldError(err, 'name') ?? fieldError(err, 'scopes')} maxLength={100} className="min-w-64" />
                <Button type="submit" variant="primary" disabled={busy}>Emitir token</Button>
              </div>
            </form>
          )}
        </Card>
      )}
      <Card title="Tokens">
        {items === null ? <Skeleton /> : items.length === 0 ? <Empty>No hay tokens emitidos.</Empty> : (
          <TableWrap>
            <table className="data-table min-w-[720px]">
              <thead>
                <tr>
                  <th scope="col">Nombre</th>
                  <th scope="col">Prefijo</th>
                  <th scope="col">Permisos</th>
                  <th scope="col">Último uso</th>
                  <th scope="col">Estado</th>
                  {editable && <th scope="col"><span className="sr-only">Acciones</span></th>}
                </tr>
              </thead>
              <tbody>
                {items.map((t) => (
                  <tr key={t.id}>
                    <th scope="row" className="font-medium">{t.name}</th>
                    <td className="font-mono text-xs">{t.prefix}…</td>
                    <td>{t.scopes.map((s) => SCOPE_LABELS[s] ?? s).join(', ')}</td>
                    <td>{t.last_used_at ? formatDateTime(t.last_used_at) : 'Nunca'}</td>
                    <td><Badge tone={t.revoked_at ? 'soft' : 'neutral'}>{t.revoked_at ? 'Revocado' : 'Activo'}</Badge></td>
                    {editable && (
                      <td className="text-right">
                        {!t.revoked_at && <Button variant="danger" aria-label={`Revocar token ${t.name}`} onClick={() => revoke(t)}>Revocar</Button>}
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </TableWrap>
        )}
      </Card>
    </>
  )
}
