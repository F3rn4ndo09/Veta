import { useState, type FormEvent } from 'react'
import { api, errorMessage } from '../api'
import { Alert, Button, Card, PageHeader, TextField } from '../components/ui'

/** Self-service password change: proves the current password; other sessions end. */
export function ChangePasswordForm() {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [repeat, setRepeat] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setError('')
    setNotice('')
    if (next !== repeat) {
      setError('Las contraseñas nuevas no coinciden.')
      return
    }
    setBusy(true)
    try {
      await api.post('/auth/password', { current_password: current, new_password: next })
      setCurrent('')
      setNext('')
      setRepeat('')
      setNotice('Contraseña cambiada. Se cerraron sus otras sesiones abiertas.')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} className="flex max-w-md flex-col gap-4" noValidate>
      {error && <Alert>{error}</Alert>}
      {notice && <Alert tone="success">{notice}</Alert>}
      <TextField label="Contraseña actual" type="password" autoComplete="current-password" required value={current} onChange={(e) => setCurrent(e.target.value)} />
      <TextField label="Contraseña nueva" type="password" autoComplete="new-password" required hint="Mínimo 12 caracteres" value={next} onChange={(e) => setNext(e.target.value)} />
      <TextField label="Repita la contraseña nueva" type="password" autoComplete="new-password" required value={repeat} onChange={(e) => setRepeat(e.target.value)} />
      <div>
        <Button type="submit" variant="primary" disabled={busy || !current || !next || !repeat}>
          {busy ? 'Guardando…' : 'Cambiar contraseña'}
        </Button>
      </div>
    </form>
  )
}

export function ChangePasswordPage() {
  return (
    <>
      <PageHeader eyebrow="Mi cuenta" title="Cambiar contraseña" />
      <Card>
        <ChangePasswordForm />
      </Card>
    </>
  )
}
