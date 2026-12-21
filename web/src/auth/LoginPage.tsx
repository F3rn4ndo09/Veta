import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { api, errorMessage } from '../api'
import { AuthLayout } from '../components/Brand'
import { Alert, Button, TextField } from '../components/ui'

interface LoginResponse {
  mfa_required: boolean
}

/**
 * Email + password. With 2FA enabled the server answers mfa_required and the
 * session waits for the code at /mfa; otherwise the user goes home.
 * onLoggedIn lets the app reload the session (skipped while MFA is pending).
 */
export function LoginPage({ onLoggedIn }: { onLoggedIn: () => Promise<unknown> | void }) {
  const navigate = useNavigate()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      const res = await api.post<LoginResponse>('/auth/login', { email, password })
      if (res.mfa_required) {
        navigate('/mfa', { replace: true })
        return
      }
      await onLoggedIn()
      navigate('/', { replace: true })
    } catch (err) {
      setError(errorMessage(err))
      setBusy(false)
    }
  }

  return (
    <AuthLayout>
      <h1 className="m-0 font-serif text-3xl font-medium text-title">Iniciar sesión</h1>
      <p className="mt-2 mb-6 text-sm text-sub">Ingrese con su correo de Supellex.</p>
      <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
        {error && <Alert>{error}</Alert>}
        <TextField label="Correo electrónico" type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />
        <TextField label="Contraseña" type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
        <Button type="submit" variant="primary" disabled={busy} className="mt-2">
          {busy ? 'Ingresando…' : 'Ingresar'}
        </Button>
      </form>
    </AuthLayout>
  )
}
