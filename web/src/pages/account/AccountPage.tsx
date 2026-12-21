// /cuenta «Mi cuenta» (spec v0.4.0 §6): profile, password, two-step
// verification, open sessions, theme and the download of one's own data.
import { Monitor, Moon, ShieldCheck, Sun } from 'lucide-react'
import { type FormEvent, useCallback, useEffect, useRef, useState } from 'react'
import { api, errorMessage, type User } from '../../api'
import { secretFrom } from '../../auth/MfaPage'
import { useSession } from '../../auth/session'
import { Skeleton } from '../../components/Loaders'
import { QrCode } from '../../components/QrCode'
import { Alert, Badge, Button, Card, Checkbox, PageHeader, TextField } from '../../components/ui'
import { type ThemeChoice, useTheme } from '../../layout/theme'
import { ChangePasswordForm } from '../ChangePasswordPage'

interface AccountUser extends User {
  phone: string
  job_title: string
}

interface Account {
  user: AccountUser
  roles: { key: string; name: string; sede: string | null }[]
  mfa_required: boolean
  mfa_available: boolean
}

interface SessionInfo {
  id: string
  created_at: string
  last_seen_at: string
  expires_at: string
  ip: string
  user_agent: string
}

const when = new Intl.DateTimeFormat('es-CO', { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })

/** "iPhone · Safari", "Windows · Chrome" from a user agent. */
export function deviceName(ua: string): string {
  const os = /iPhone/.test(ua) ? 'iPhone' : /iPad/.test(ua) ? 'iPad' : /Android/.test(ua) ? 'Android'
    : /Windows/.test(ua) ? 'Windows' : /Mac OS X|Macintosh/.test(ua) ? 'Mac' : /Linux/.test(ua) ? 'Linux' : ''
  const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : ''
  return [os, browser].filter(Boolean).join(' · ') || 'Navegador desconocido'
}

function Profile({ account, onSaved }: { account: Account; onSaved: (a: Account) => void }) {
  const [fullName, setFullName] = useState(account.user.full_name)
  const [phone, setPhone] = useState(account.user.phone)
  const [jobTitle, setJobTitle] = useState(account.user.job_title)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  async function submit(e: FormEvent) {
    e.preventDefault()
    setError('')
    setNotice('')
    if (!fullName.trim()) return setError('Escriba su nombre.')
    setBusy(true)
    try {
      onSaved(await api.patch<Account>('/account', { full_name: fullName.trim(), phone: phone.trim(), job_title: jobTitle.trim() }))
      setNotice('Perfil guardado.')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card title="Perfil">
      <form onSubmit={submit} noValidate className="flex flex-col gap-4">
        {error && <Alert>{error}</Alert>}
        {notice && <Alert tone="success">{notice}</Alert>}
        <dl className="m-0 grid gap-3 sm:grid-cols-2">
          <div><dt className="text-xs text-sub">Correo</dt><dd className="m-0 text-sm text-ink">{account.user.email}</dd></div>
          <div>
            <dt className="text-xs text-sub">Roles</dt>
            <dd className="m-0 flex flex-wrap gap-1.5 pt-0.5">
              {account.roles.length === 0 ? <span className="text-sm text-sub">Sin roles</span> : account.roles.map((r) => (
                <Badge key={r.key + (r.sede ?? '')}>{r.name}{r.sede ? ` · ${r.sede}` : ''}</Badge>
              ))}
            </dd>
          </div>
        </dl>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField label="Nombre completo" autoComplete="name" maxLength={200} value={fullName} onChange={(e) => setFullName(e.target.value)} />
          <TextField label="Cargo" autoComplete="organization-title" maxLength={100} value={jobTitle} onChange={(e) => setJobTitle(e.target.value)} />
          <TextField label="Teléfono" type="tel" autoComplete="tel" maxLength={30} value={phone} onChange={(e) => setPhone(e.target.value)} />
        </div>
        <div><Button type="submit" variant="primary" busy={busy}>Guardar perfil</Button></div>
      </form>
    </Card>
  )
}

function TwoStep({ account, onChange }: { account: Account; onChange: () => Promise<void> }) {
  const [step, setStep] = useState<'idle' | 'enroll' | 'codes' | 'disable'>('idle')
  const [uri, setUri] = useState('')
  const [code, setCode] = useState('')
  const [password, setPassword] = useState('')
  const [codes, setCodes] = useState<string[]>([])
  const [saved, setSaved] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const enrolling = useRef(false)

  async function startEnroll() {
    if (enrolling.current) return
    enrolling.current = true
    setError('')
    setBusy(true)
    try {
      const r = await api.post<{ secret_uri: string }>('/auth/mfa/enroll')
      setUri(r.secret_uri)
      setStep('enroll')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
      enrolling.current = false
    }
  }

  async function confirm(e: FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      const r = await api.post<{ recovery_codes: string[] }>('/auth/mfa/confirm', { code: code.trim() })
      setCodes(r.recovery_codes)
      setCode('')
      setStep('codes')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  async function disable(e: FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      await api.post('/account/mfa/disable', { password, code: code.trim() })
      setPassword('')
      setCode('')
      setStep('idle')
      await onChange()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const enabled = account.user.totp_enabled
  return (
    <Card title="Verificación en dos pasos">
      <div className="flex flex-col gap-4">
        {error && <Alert>{error}</Alert>}
        <p className="m-0 flex items-center gap-2 text-sm text-ink">
          <ShieldCheck aria-hidden="true" className={'size-5 ' + (enabled ? 'text-ok' : 'text-sub')} />
          {enabled ? 'Activa: al iniciar sesión se le pide un código de su aplicación.' : 'Inactiva.'}
        </p>
        {!account.mfa_available ? (
          <p className="m-0 text-sm text-sub">La verificación en dos pasos no está disponible en este servidor.</p>
        ) : step === 'codes' ? (
          <>
            <Alert tone="info">
              <strong className="font-semibold">Guarde estos códigos en un lugar seguro.</strong> Cada uno sirve una sola vez si pierde su teléfono y no se volverán a mostrar.
            </Alert>
            <ul aria-label="Códigos de recuperación" className="m-0 grid max-w-sm list-none grid-cols-2 gap-2 rounded-md bg-surface-2 p-4 font-mono text-sm text-ink">
              {codes.map((c) => <li key={c}>{c}</li>)}
            </ul>
            <Checkbox label="Ya guardé mis códigos de recuperación" checked={saved} onChange={(e) => setSaved(e.target.checked)} />
            <div><Button variant="primary" disabled={!saved} onClick={async () => { setStep('idle'); await onChange() }}>Listo</Button></div>
          </>
        ) : step === 'enroll' ? (
          <div className="flex flex-col gap-4 sm:flex-row sm:items-start">
            <div className="flex justify-center rounded-md border border-line p-3">
              <QrCode value={uri} label="Código QR para la aplicación de autenticación" />
            </div>
            <form onSubmit={confirm} noValidate className="flex max-w-sm flex-col gap-4">
              <p className="m-0 text-sm text-sub">Escanee el código con Google Authenticator, Microsoft Authenticator u otra aplicación y escriba el código que muestra.</p>
              <div className="flex flex-col gap-1">
                <span className="text-xs text-sub">¿No puede escanear? Clave para ingreso manual</span>
                <code className="rounded-md bg-surface-2 px-3 py-2.5 font-mono text-sm break-all text-ink select-all">{secretFrom(uri)}</code>
              </div>
              <TextField label="Código de 6 dígitos" inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={code} onChange={(e) => setCode(e.target.value)} />
              <div className="flex gap-2">
                <Button type="submit" variant="primary" busy={busy} disabled={code.trim().length < 6}>Activar</Button>
                <Button type="button" onClick={() => setStep('idle')}>Cancelar</Button>
              </div>
            </form>
          </div>
        ) : step === 'disable' ? (
          <form onSubmit={disable} noValidate className="flex max-w-sm flex-col gap-4">
            <TextField label="Contraseña" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
            <TextField label="Código de la aplicación" inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={code} onChange={(e) => setCode(e.target.value)} />
            <div className="flex gap-2">
              <Button type="submit" variant="primary" busy={busy} disabled={!password || code.trim().length < 6}>Desactivar verificación</Button>
              <Button type="button" onClick={() => setStep('idle')}>Cancelar</Button>
            </div>
          </form>
        ) : enabled ? (
          account.mfa_required ? (
            <p className="m-0 text-sm text-sub">Su rol exige la verificación en dos pasos; no se puede desactivar.</p>
          ) : (
            <div><Button onClick={() => { setError(''); setStep('disable') }}>Desactivar</Button></div>
          )
        ) : (
          <div><Button variant="primary" busy={busy} onClick={startEnroll}>Activar verificación en dos pasos</Button></div>
        )}
      </div>
    </Card>
  )
}

function Sessions() {
  const [data, setData] = useState<{ items: SessionInfo[]; current: string } | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  const load = useCallback(async () => {
    try {
      setData(await api.get<{ items: SessionInfo[]; current: string }>('/account/sessions'))
    } catch (err) {
      setError(errorMessage(err))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  async function revoke(id: string) {
    setError('')
    setNotice('')
    try {
      await api.del(`/account/sessions/${id}`)
      setData((d) => (d ? { ...d, items: d.items.filter((s) => s.id !== id) } : d))
    } catch (err) {
      setError(errorMessage(err))
    }
  }

  async function revokeOthers() {
    setError('')
    try {
      const r = await api.post<{ revoked: number }>('/account/sessions/revoke-others')
      setNotice(r.revoked === 1 ? 'Se cerró 1 sesión.' : `Se cerraron ${r.revoked} sesiones.`)
      await load()
    } catch (err) {
      setError(errorMessage(err))
    }
  }

  const others = data ? data.items.filter((s) => s.id !== data.current).length : 0
  return (
    <Card title="Sesiones abiertas" actions={others > 0 ? <Button onClick={revokeOthers}>Cerrar las demás</Button> : undefined}>
      {error && <Alert>{error}</Alert>}
      {notice && <Alert tone="success">{notice}</Alert>}
      {!data ? <Skeleton rows={2} /> : (
        <ul aria-label="Sesiones abiertas" className="m-0 flex list-none flex-col divide-y divide-line p-0">
          {data.items.map((s) => {
            const name = deviceName(s.user_agent)
            return (
              <li key={s.id} className="flex flex-wrap items-center gap-3 py-3">
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="text-sm text-ink">{name} {s.id === data.current && <Badge tone="strong">Esta sesión</Badge>}</span>
                  <span className="text-xs text-sub">{s.ip}</span>
                  <span className="text-xs text-sub">Último uso {when.format(new Date(s.last_seen_at))} · inició {when.format(new Date(s.created_at))}</span>
                </div>
                {s.id !== data.current && <Button aria-label={`Cerrar la sesión de ${name}`} onClick={() => revoke(s.id)}>Cerrar</Button>}
              </li>
            )
          })}
        </ul>
      )}
    </Card>
  )
}

const THEMES: { value: ThemeChoice; label: string; icon: typeof Sun }[] = [
  { value: 'system', label: 'Como el sistema', icon: Monitor },
  { value: 'light', label: 'Claro', icon: Sun },
  { value: 'dark', label: 'Oscuro', icon: Moon },
]

function Theme() {
  const { choice, setChoice } = useTheme()
  return (
    <Card title="Apariencia">
      <fieldset className="m-0 flex flex-wrap gap-2 border-0 p-0">
        <legend className="sr-only">Tema</legend>
        {THEMES.map((t) => (
          <label key={t.value} className={'press flex min-h-11 cursor-pointer items-center gap-2 rounded-md border px-3 text-sm ' + (choice === t.value ? 'border-brand bg-brand/10 font-medium text-brand-ink' : 'border-line text-ink hover:bg-brand/5')}>
            <input type="radio" name="tema" value={t.value} checked={choice === t.value} onChange={() => setChoice(t.value)} className="sr-only" />
            <t.icon aria-hidden="true" className="size-4" /> {t.label}
          </label>
        ))}
      </fieldset>
    </Card>
  )
}

export function AccountPage() {
  const { refresh } = useSession()
  const [account, setAccount] = useState<Account | null>(null)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    try {
      setAccount(await api.get<Account>('/account'))
    } catch (err) {
      setError(errorMessage(err))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  return (
    <>
      <PageHeader eyebrow="Cuenta" title="Mi cuenta" text="Sus datos, su seguridad y sus preferencias." />
      {error && <Alert>{error}</Alert>}
      {!account ? <Card><Skeleton rows={5} /></Card> : (
        <div className="grid items-start gap-6 xl:grid-cols-2">
          <div className="flex flex-col gap-6">
            <Profile account={account} onSaved={(a) => { setAccount(a); void refresh() }} />
            <Card title="Contraseña"><ChangePasswordForm /></Card>
            <Theme />
          </div>
          <div className="flex flex-col gap-6">
            <TwoStep account={account} onChange={async () => { await load(); await refresh() }} />
            <Sessions />
            <Card title="Mis datos">
              <p className="mt-0 mb-4 text-sm text-sub">Descargue en un archivo JSON lo que Veta guarda de usted: perfil, roles, sesiones, tickets, comentarios, avisos y su actividad.</p>
              <a href="/api/v1/account/export" download className="press inline-flex min-h-11 items-center rounded-md border border-field px-4 text-sm text-ink no-underline hover:bg-brand/10 hover:text-ink">
                Descargar mis datos
              </a>
            </Card>
          </div>
        </div>
      )}
    </>
  )
}
