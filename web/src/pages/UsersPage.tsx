import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, errorMessage, query, type ListResponse } from '../api'
import { useSession } from '../auth/session'
import { Alert, Badge, Button, Card, Checkbox, Empty, PageHeader, Pager, SelectField, TableWrap, TextField } from '../components/ui'
import type { Role } from './RolesPage'
import type { Sede } from './SedesPage'
import { SystemTabs } from './SystemTabs'
import { Skeleton } from '../components/Loaders'

interface Assignment {
  role_id: string
  role_key: string
  sede_id: string | null
}

interface UserView {
  id: string
  email: string
  full_name: string
  phone?: string
  job_title?: string
  active: boolean
  totp_enabled: boolean
  locked_until: string | null
  roles: Assignment[]
}

const PAGE = 25

function CreateUser({ onDone, onCancel }: { onDone: (u: UserView) => void; onCancel: () => void }) {
  const [email, setEmail] = useState('')
  const [fullName, setFullName] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function submit(e: FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      onDone(await api.post<UserView>('/users', { email, full_name: fullName, password }))
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Card title="Nuevo usuario">
      <form onSubmit={submit} className="grid grid-cols-1 gap-4 md:grid-cols-3" noValidate>
        {error && <div className="md:col-span-3"><Alert>{error}</Alert></div>}
        <TextField label="Nombre completo" value={fullName} onChange={(e) => setFullName(e.target.value)} required />
        <TextField label="Correo electrónico" type="email" autoComplete="off" value={email} onChange={(e) => setEmail(e.target.value)} required />
        <TextField label="Contraseña inicial" type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} required hint="Mínimo 12 caracteres" />
        <div className="flex gap-3 md:col-span-3">
          <Button type="submit" variant="primary" disabled={busy}>{busy ? 'Creando…' : 'Crear usuario'}</Button>
          <Button onClick={onCancel}>Cancelar</Button>
        </div>
      </form>
    </Card>
  )
}

/** Profile, roles (with sede scope), activation and 2FA reset of one user. */
function ManageUser({ user, roles, sedes, onChanged, onClose }: {
  user: UserView
  roles: Role[]
  sedes: Sede[]
  onChanged: (u: UserView | null) => void
  onClose: () => void
}) {
  const { can, me } = useSession()
  const [fullName, setFullName] = useState(user.full_name)
  const [email, setEmail] = useState(user.email)
  const [phone, setPhone] = useState(user.phone ?? '')
  const [jobTitle, setJobTitle] = useState(user.job_title ?? '')
  // role_key -> sede scope ('' = todas las sedes)
  const [assigned, setAssigned] = useState<Record<string, string>>(() =>
    Object.fromEntries(user.roles.map((a) => [a.role_key, a.sede_id ?? ''])),
  )
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [newPassword, setNewPassword] = useState('')

  async function run(action: () => Promise<UserView | null>, ok: string) {
    setError('')
    setNotice('')
    setBusy(true)
    try {
      const u = await action()
      onChanged(u)
      setNotice(ok)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const saveProfile = (e: FormEvent) => {
    e.preventDefault()
    run(() => api.patch<UserView>(`/users/${user.id}`, { full_name: fullName, email, phone: phone.trim(), job_title: jobTitle.trim() }), 'Datos guardados.')
  }
  const saveRoles = (e: FormEvent) => {
    e.preventDefault()
    const body = Object.entries(assigned).map(([role_key, sede]) => ({ role_key, sede_id: sede || null }))
    run(() => api.post<UserView>(`/users/${user.id}/roles`, { roles: body }), 'Roles guardados. Las sesiones abiertas del usuario se cerraron.')
  }
  const self = me?.user.id === user.id
  const sedeName = (id: string | null) => (id ? sedes.find((s) => s.id === id)?.name ?? 'Sede' : 'Todas las sedes')

  return (
    <Card title={user.full_name} actions={<Button onClick={onClose}>Cerrar</Button>}>
      {error && <Alert>{error}</Alert>}
      {notice && <Alert tone="success">{notice}</Alert>}

      {can('sistema.usuarios.editar') && (
        <form onSubmit={saveProfile} className="grid grid-cols-1 items-end gap-4 md:grid-cols-2" noValidate>
          <TextField label="Nombre completo" value={fullName} onChange={(e) => setFullName(e.target.value)} />
          <TextField label="Correo electrónico" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
          <TextField label="Cargo" value={jobTitle} maxLength={100} onChange={(e) => setJobTitle(e.target.value)} />
          <TextField label="Teléfono" type="tel" value={phone} maxLength={30} onChange={(e) => setPhone(e.target.value)} />
          <div><Button type="submit" disabled={busy}>Guardar datos</Button></div>
        </form>
      )}

      <section aria-labelledby="roles-h" className="flex flex-col gap-2">
        <h3 id="roles-h" className="m-0 font-serif text-lg font-medium">Roles</h3>
        {can('sistema.usuarios.editar') && roles.length > 0 ? (
          <form onSubmit={saveRoles} className="flex flex-col gap-1">
            {roles.map((r) => {
              const on = r.key in assigned
              return (
                <div key={r.key} className="flex flex-wrap items-center gap-x-4 border-b border-line py-1 last:border-b-0">
                  <Checkbox
                    label={r.name + (r.requires_mfa ? ' · exige 2FA' : '')}
                    checked={on}
                    onChange={(e) => {
                      const next = { ...assigned }
                      if (e.target.checked) next[r.key] = ''
                      else delete next[r.key]
                      setAssigned(next)
                    }}
                    className="min-w-72 flex-1"
                  />
                  {on && sedes.length > 0 && (
                    <SelectField label={`Alcance de ${r.name}`} value={assigned[r.key]} onChange={(e) => setAssigned({ ...assigned, [r.key]: e.target.value })} className="w-56">
                      <option value="">Todas las sedes</option>
                      {sedes.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
                    </SelectField>
                  )}
                </div>
              )
            })}
            <div className="mt-2"><Button type="submit" variant="primary" disabled={busy}>Guardar roles</Button></div>
          </form>
        ) : (
          <ul className="m-0 flex list-none flex-wrap gap-2 p-0">
            {user.roles.length === 0 && <li className="text-sm text-sub">Sin roles asignados.</li>}
            {user.roles.map((a) => (
              <li key={a.role_key + (a.sede_id ?? '')}><Badge>{roles.find((r) => r.key === a.role_key)?.name ?? a.role_key} · {sedeName(a.sede_id)}</Badge></li>
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="acceso-h" className="flex flex-col gap-3">
        <h3 id="acceso-h" className="m-0 font-serif text-lg font-medium">Acceso</h3>
        <p className="m-0 text-sm text-sub">
          Verificación en dos pasos: <strong className="font-medium text-ink">{user.totp_enabled ? 'activa' : 'no activada'}</strong>
        </p>
        <div className="flex flex-wrap gap-3">
          {can('sistema.usuarios.desactivar') && !self && (
            <Button
              variant={user.active ? 'danger' : 'secondary'}
              disabled={busy}
              onClick={() => run(() => api.patch<UserView>(`/users/${user.id}`, { active: !user.active }), user.active ? 'Usuario desactivado.' : 'Usuario activado.')}
            >
              {user.active ? 'Desactivar usuario' : 'Activar usuario'}
            </Button>
          )}
          {can('sistema.usuarios.editar') && user.totp_enabled && (
            <Button
              disabled={busy}
              onClick={() => run(async () => {
                await api.post(`/users/${user.id}/reset-mfa`)
                return { ...user, totp_enabled: false }
              }, 'Verificación en dos pasos restablecida. El usuario deberá activarla de nuevo.')}
            >
              Restablecer 2FA
            </Button>
          )}
        </div>
        {can('sistema.usuarios.editar') && !self && (
          <form
            className="flex flex-wrap items-end gap-3"
            noValidate
            onSubmit={(e) => {
              e.preventDefault()
              run(async () => {
                await api.post(`/users/${user.id}/password`, { password: newPassword })
                setNewPassword('')
                return { ...user, locked_until: null }
              }, 'Contraseña restablecida. Las sesiones abiertas del usuario se cerraron; entréguele la nueva contraseña por un canal seguro.')
            }}
          >
            <TextField
              label="Nueva contraseña"
              type="password"
              autoComplete="new-password"
              hint="Mínimo 12 caracteres"
              value={newPassword}
              onChange={(e) => setNewPassword(e.target.value)}
              className="min-w-64 flex-1"
            />
            <Button type="submit" disabled={busy || newPassword === ''}>Restablecer contraseña</Button>
          </form>
        )}
      </section>
    </Card>
  )
}

export function UsersPage() {
  const { can } = useSession()
  const [q, setQ] = useState('')
  const [search, setSearch] = useState('')
  const [offset, setOffset] = useState(0)
  const [data, setData] = useState<{ items: UserView[]; total: number } | null>(null)
  const [roles, setRoles] = useState<Role[]>([])
  const [sedes, setSedes] = useState<Sede[]>([])
  const [error, setError] = useState('')
  const [creating, setCreating] = useState(false)
  const [selected, setSelected] = useState<UserView | null>(null)

  const load = useCallback(() => {
    setError('')
    api.get<ListResponse<UserView>>('/users' + query({ q: search, limit: PAGE, offset }))
      .then((r) => setData({ items: r.items, total: r.total ?? r.items.length }))
      .catch((e) => setError(errorMessage(e)))
  }, [search, offset])
  useEffect(load, [load])

  useEffect(() => {
    if (can('sistema.roles.ver')) api.get<ListResponse<Role>>('/roles').then((r) => setRoles(r.items)).catch(() => {})
    if (can('core.sedes.ver')) api.get<ListResponse<Sede>>('/sedes').then((r) => setSedes(r.items)).catch(() => {})
  }, [can])

  const roleName = (key: string) => roles.find((r) => r.key === key)?.name ?? key

  return (
    <>
      <PageHeader eyebrow="Gestión TIC" title="Usuarios y roles">
        {can('sistema.usuarios.crear') && !creating && <Button variant="primary" onClick={() => setCreating(true)}>+ Nuevo usuario</Button>}
      </PageHeader>
      <SystemTabs />
      {error && <Alert>{error}</Alert>}
      {creating && (
        <CreateUser
          onCancel={() => setCreating(false)}
          onDone={(u) => {
            setCreating(false)
            setSelected(u)
            load()
          }}
        />
      )}
      {selected && (
        <ManageUser
          key={selected.id}
          user={selected}
          roles={roles}
          sedes={sedes}
          onClose={() => setSelected(null)}
          onChanged={(u) => {
            if (u) setSelected(u)
            load()
          }}
        />
      )}
      <Card>
        <form role="search" className="flex flex-wrap items-end gap-3" onSubmit={(e) => { e.preventDefault(); setOffset(0); setSearch(q.trim()) }}>
          <TextField label="Buscar por nombre o correo" type="search" value={q} onChange={(e) => setQ(e.target.value)} className="min-w-64 flex-1" />
          <Button type="submit">Buscar</Button>
        </form>
        {data === null ? <Skeleton /> : data.items.length === 0 ? <Empty>No se encontraron usuarios.</Empty> : (
          <>
            <TableWrap>
              <table className="data-table min-w-[760px]">
                <thead>
                  <tr>
                    <th scope="col">Nombre</th>
                    <th scope="col">Correo</th>
                    <th scope="col">Roles</th>
                    <th scope="col">2FA</th>
                    <th scope="col">Estado</th>
                    <th scope="col"><span className="sr-only">Acciones</span></th>
                  </tr>
                </thead>
                <tbody>
                  {data.items.map((u) => (
                    <tr key={u.id}>
                      <th scope="row" className="font-medium">{u.full_name}</th>
                      <td className="break-all">{u.email}</td>
                      <td>
                        <div className="flex flex-wrap gap-1">
                          {u.roles.length === 0 ? <span className="text-sub">—</span> : u.roles.map((a) => <Badge key={a.role_key + (a.sede_id ?? '')}>{roleName(a.role_key)}</Badge>)}
                        </div>
                      </td>
                      <td>{u.totp_enabled ? 'Activa' : 'No'}</td>
                      <td><Badge tone={u.active ? 'neutral' : 'soft'}>{u.active ? 'Activo' : 'Inactivo'}</Badge></td>
                      <td className="text-right"><Button onClick={() => setSelected(u)} aria-label={`Gestionar ${u.full_name}`}>Gestionar</Button></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </TableWrap>
            <Pager offset={offset} limit={PAGE} total={data.total} onChange={setOffset} />
          </>
        )}
      </Card>
    </>
  )
}
