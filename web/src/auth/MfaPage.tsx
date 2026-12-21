import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { api, ApiError, errorMessage } from '../api'
import { AuthLayout } from '../components/Brand'
import { QrCode } from '../components/QrCode'
import { Alert, Button, Checkbox, TextField } from '../components/ui'
import { useSession } from './session'

type Props = { onDone: () => Promise<unknown> | void }

/**
 * Lets someone stuck at a second-factor step (no phone at hand, a shared
 * showroom PC) end the session instead of leaving it open.
 */
export function MfaLogout() {
  const { logout } = useSession()
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  async function out() {
    setBusy(true)
    try {
      await logout()
    } catch {
      // The session is forgotten locally anyway; the server one expires.
    }
    navigate('/login', { replace: true })
  }
  return (
    <div className="mt-6 border-t border-line pt-4">
      <Button className="w-full" disabled={busy} onClick={out}>Cerrar sesión</Button>
    </div>
  )
}

/** Second step of login: TOTP code or a recovery code. */
export function MfaVerifyPage({ onDone }: Props) {
  const navigate = useNavigate()
  const [code, setCode] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      await api.post('/auth/mfa/verify', { code: code.trim() })
      await onDone()
      navigate('/', { replace: true })
    } catch (err) {
      // invalid_code keeps the user here (api.ts does not redirect it).
      setError(errorMessage(err))
      setBusy(false)
    }
  }

  return (
    <AuthLayout>
      <h1 className="m-0 font-serif text-3xl font-medium text-title">Verificación en dos pasos</h1>
      <p className="mt-2 mb-6 text-sm text-sub">
        Escriba el código de 6 dígitos de su aplicación de autenticación, o uno de sus códigos de recuperación.
      </p>
      <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
        {error && <Alert>{error}</Alert>}
        <TextField label="Código" inputMode="text" autoComplete="one-time-code" autoFocus required value={code} onChange={(e) => setCode(e.target.value)} />
        <Button type="submit" variant="primary" disabled={busy || code.trim() === ''}>
          {busy ? 'Verificando…' : 'Verificar'}
        </Button>
      </form>
      <MfaLogout />
    </AuthLayout>
  )
}

export function secretFrom(uri: string): string {
  try {
    const s = new URL(uri).searchParams.get('secret') ?? ''
    return s.replace(/(.{4})/g, '$1 ').trim()
  } catch {
    return ''
  }
}

/** 2FA enrolment: QR + manual secret, confirm with a code, then show recovery codes once. */
export function MfaEnrollPage({ onDone }: Props) {
  const navigate = useNavigate()
  const [uri, setUri] = useState('')
  const [code, setCode] = useState('')
  const [codes, setCodes] = useState<string[] | null>(null)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const started = useRef(false)

  useEffect(() => {
    if (started.current) return // StrictMode double effect: enrol once
    started.current = true
    api
      .post<{ secret_uri: string }>('/auth/mfa/enroll')
      .then((r) => setUri(r.secret_uri))
      .catch((err) => {
        if (err instanceof ApiError && err.code === 'already_enrolled') {
          navigate('/', { replace: true })
          return
        }
        setError(errorMessage(err))
      })
  }, [navigate])

  async function confirm(e: FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      const r = await api.post<{ recovery_codes: string[] }>('/auth/mfa/confirm', { code: code.trim() })
      setCodes(r.recovery_codes)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  async function finish() {
    await onDone()
    navigate('/', { replace: true })
  }

  if (codes) {
    return (
      <AuthLayout>
        <h1 className="m-0 font-serif text-3xl font-medium text-title">Códigos de recuperación</h1>
        <div className="mt-4 flex flex-col gap-4">
          <Alert tone="info">
            <strong className="font-semibold">Guárdelos ahora en un lugar seguro.</strong> Cada código sirve una sola vez si pierde
            su teléfono, y no se volverán a mostrar.
          </Alert>
          <ul aria-label="Códigos de recuperación" className="m-0 grid list-none grid-cols-2 gap-2 rounded-md bg-surface-2 p-4 font-mono text-sm text-ink">
            {codes.map((c) => <li key={c}>{c}</li>)}
          </ul>
          <Checkbox label="Ya guardé mis códigos de recuperación" checked={saved} onChange={(e) => setSaved(e.target.checked)} />
          <Button variant="primary" disabled={!saved} onClick={finish}>Continuar al portal</Button>
        </div>
      </AuthLayout>
    )
  }

  const secret = secretFrom(uri)
  return (
    <AuthLayout>
      <h1 className="m-0 font-serif text-3xl font-medium text-title">Active la verificación en dos pasos</h1>
      <p className="mt-2 mb-5 text-sm text-sub">
        Su rol exige un segundo factor. Escanee el código con una aplicación de autenticación (Google Authenticator, Microsoft
        Authenticator, 1Password…) y escriba el código que muestra.
      </p>
      {error && <div className="mb-4"><Alert>{error}</Alert></div>}
      {uri && (
        <div className="flex flex-col gap-5">
          <div className="flex justify-center rounded-md border border-line p-3">
            <QrCode value={uri} label="Código QR para la aplicación de autenticación" />
          </div>
          <div className="flex flex-col gap-1">
            <span className="text-xs text-sub">¿No puede escanear? Clave para ingreso manual</span>
            <code className="rounded-md bg-surface-2 px-3 py-2.5 font-mono text-sm break-all text-ink select-all">{secret}</code>
          </div>
          <form onSubmit={confirm} className="flex flex-col gap-4" noValidate>
            <TextField label="Código de 6 dígitos" inputMode="numeric" autoComplete="one-time-code" maxLength={6} required value={code} onChange={(e) => setCode(e.target.value)} />
            <Button type="submit" variant="primary" disabled={busy || code.trim().length < 6}>
              {busy ? 'Activando…' : 'Activar'}
            </Button>
          </form>
        </div>
      )}
      <MfaLogout />
    </AuthLayout>
  )
}
