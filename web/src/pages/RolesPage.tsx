import { useCallback, useEffect, useState } from 'react'
import { api, errorMessage, type ListResponse } from '../api'
import { useSession } from '../auth/session'
import { Alert, Badge, Button, Card, Checkbox, Empty, PageHeader, TableWrap } from '../components/ui'
import { SystemTabs } from './SystemTabs'
import { Skeleton } from '../components/Loaders'

export interface Role {
  id: string
  key: string
  name: string
  requires_mfa: boolean
  system: boolean
  permissions: string[]
}

interface PermissionDef {
  key: string
  module: string
  label: string
}

const ADMIN_ROLE = 'admin_sistema'

function RoleEditor({ role, catalog, onSaved, onClose }: { role: Role; catalog: PermissionDef[]; onSaved: (r: Role) => void; onClose: () => void }) {
  const { can } = useSession()
  const [perms, setPerms] = useState(() => new Set(role.permissions))
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const editable = can('sistema.roles.editar') && role.key !== ADMIN_ROLE
  const modules = [...new Set(catalog.map((p) => p.module))]

  async function save() {
    setError('')
    setNotice('')
    setBusy(true)
    try {
      const r = await api.put<Role>(`/roles/${role.id}/permissions`, { permissions: [...perms].sort() })
      onSaved(r)
      setNotice('Permisos guardados.')
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card title={`Permisos de ${role.name}`} actions={<Button onClick={onClose}>Cerrar</Button>}>
      {role.key === ADMIN_ROLE && <Alert tone="info">El administrador del sistema tiene todos los permisos y no se puede editar.</Alert>}
      {error && <Alert>{error}</Alert>}
      {notice && <Alert tone="success">{notice}</Alert>}
      <div className="grid grid-cols-1 gap-6 md:grid-cols-2">
        {modules.map((m) => (
          <fieldset key={m} className="m-0 flex flex-col border-0 p-0">
            <legend className="mb-1 text-xs tracking-[0.16em] text-brand-ink uppercase">{m}</legend>
            {catalog.filter((p) => p.module === m).map((p) => (
              <Checkbox
                key={p.key}
                label={p.label}
                checked={perms.has(p.key)}
                disabled={!editable}
                onChange={(e) => {
                  const next = new Set(perms)
                  if (e.target.checked) next.add(p.key)
                  else next.delete(p.key)
                  setPerms(next)
                }}
              />
            ))}
          </fieldset>
        ))}
      </div>
      {editable && <div><Button variant="primary" disabled={busy} onClick={save}>{busy ? 'Guardando…' : 'Guardar permisos'}</Button></div>}
    </Card>
  )
}

export function RolesPage() {
  const [roles, setRoles] = useState<Role[] | null>(null)
  const [catalog, setCatalog] = useState<PermissionDef[]>([])
  const [error, setError] = useState('')
  const [selected, setSelected] = useState<Role | null>(null)

  const load = useCallback(() => {
    Promise.all([api.get<ListResponse<Role>>('/roles'), api.get<ListResponse<PermissionDef>>('/permissions')])
      .then(([r, p]) => {
        setRoles(r.items)
        setCatalog(p.items)
      })
      .catch((e) => setError(errorMessage(e)))
  }, [])
  useEffect(load, [load])

  return (
    <>
      <PageHeader eyebrow="Gestión TIC" title="Usuarios y roles" />
      <SystemTabs />
      {error && <Alert>{error}</Alert>}
      {selected && (
        <RoleEditor
          key={selected.id}
          role={selected}
          catalog={catalog}
          onClose={() => setSelected(null)}
          onSaved={(r) => {
            setSelected(r)
            setRoles((rs) => rs?.map((x) => (x.id === r.id ? r : x)) ?? null)
          }}
        />
      )}
      <Card title="Roles">
        {roles === null ? <Skeleton /> : roles.length === 0 ? <Empty>No hay roles.</Empty> : (
          <TableWrap>
            <table className="data-table min-w-[640px]">
              <thead>
                <tr>
                  <th scope="col">Rol</th>
                  <th scope="col">2FA</th>
                  <th scope="col">Permisos</th>
                  <th scope="col"><span className="sr-only">Acciones</span></th>
                </tr>
              </thead>
              <tbody>
                {roles.map((r) => (
                  <tr key={r.id}>
                    <th scope="row" className="font-medium">{r.name}</th>
                    <td>{r.requires_mfa ? <Badge tone="strong">Obligatoria</Badge> : <span className="text-sub">Opcional</span>}</td>
                    <td>{r.permissions.length} de {catalog.length || '—'}</td>
                    <td className="text-right"><Button onClick={() => setSelected(r)} aria-label={`Ver permisos de ${r.name}`}>Ver permisos</Button></td>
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
