// Thin JSON client for /api/v1. Errors come back as ApiError carrying the
// server's Spanish message. Session-level failures are routed through the
// handlers installed with configureApi:
//   401 invalid_code / invalid_credentials -> stay on the form (caller shows it)
//   any other 401                          -> onUnauthenticated (to /login)
//   403 mfa_enrollment_required            -> onMfaEnrollment (to /mfa/enroll)
//   other 403 (forbidden, insufficient_privilege…) -> thrown for the page to show

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  /** The parsed response body, for errors that carry more than code and message. */
  readonly data: unknown
  constructor(status: number, code: string, message: string, data: unknown = null) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.data = data
  }
}

interface Handlers {
  onUnauthenticated: () => void
  onMfaEnrollment: () => void
}

let handlers: Handlers = { onUnauthenticated: () => {}, onMfaEnrollment: () => {} }

export function configureApi(h: Partial<Handlers>): void {
  handlers = { ...handlers, ...h }
}

/** 401 codes that answer a form submission rather than end the session. */
const FORM_401 = new Set(['invalid_code', 'invalid_credentials'])

const GENERIC = 'Ocurrió un error inesperado. Intente de nuevo.'
const NETWORK = 'No se pudo conectar con el servidor. Revise su conexión.'

// In-flight counter for the top progress bar (spec v0.3.0 §6).
let inflight = 0
const inflightListeners = new Set<(n: number) => void>()

/** Calls fn with the number of API requests in flight after each change. */
export function subscribeInflight(fn: (n: number) => void): () => void {
  inflightListeners.add(fn)
  return () => {
    inflightListeners.delete(fn)
  }
}

function setInflight(delta: number) {
  inflight += delta
  inflightListeners.forEach((l) => l(inflight))
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  setInflight(1)
  try {
    return await send<T>(method, path, body)
  } finally {
    setInflight(-1)
  }
}

async function send<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, credentials: 'same-origin', headers: { Accept: 'application/json' } }
  if (body instanceof FormData) {
    // The browser sets the multipart boundary itself.
    init.body = body
  } else if (body !== undefined) {
    init.headers = { ...init.headers, 'Content-Type': 'application/json' }
    init.body = JSON.stringify(body)
  }
  let res: Response
  try {
    res = await fetch('/api/v1' + path, init)
  } catch {
    throw new ApiError(0, 'network', NETWORK)
  }
  if (res.status === 204) return undefined as T
  let data: unknown = null
  try {
    data = await res.json()
  } catch {
    data = null
  }
  if (res.ok) return data as T

  const detail = (data as { error?: { code?: string; message?: string } } | null)?.error
  const err = new ApiError(res.status, detail?.code ?? 'unknown', detail?.message || GENERIC, data)
  if (res.status === 401 && !FORM_401.has(err.code)) handlers.onUnauthenticated()
  if (res.status === 403 && err.code === 'mfa_enrollment_required') handlers.onMfaEnrollment()
  throw err
}

export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body ?? {}),
  patch: <T>(path: string, body: unknown) => request<T>('PATCH', path, body),
  put: <T>(path: string, body: unknown) => request<T>('PUT', path, body),
  del: <T>(path: string) => request<T>('DELETE', path),
  /** Background calls (polling, error reports) that do not drive the top progress bar. */
  quiet: {
    get: <T>(path: string) => send<T>('GET', path),
    post: <T>(path: string, body?: unknown) => send<T>('POST', path, body ?? {}),
  },
  /** Multipart upload of one file in the field "file". */
  upload: <T>(path: string, file: File) => {
    const form = new FormData()
    form.append('file', file)
    return request<T>('POST', path, form)
  },
}

/** Builds a query string, skipping empty values. */
export function query(params: Record<string, string | number | boolean | undefined | null>): string {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === '') continue
    q.set(k, String(v))
  }
  const s = q.toString()
  return s ? '?' + s : ''
}

/** The message to show for any thrown value. */
export function errorMessage(e: unknown): string {
  if (e instanceof ApiError) return e.message
  return GENERIC
}

// ---- Shared API shapes -------------------------------------------------

export interface User {
  id: string
  email: string
  full_name: string
  totp_enabled: boolean
}

export interface Me {
  user: User
  permissions: string[]
  sedes: string[]
  all_sedes: boolean
  mfa_enrollment_required: boolean
}

export interface ListResponse<T> {
  items: T[]
  total?: number
}

export interface Notification {
  id: number
  kind: string
  title: string
  body: string
  /** In-app path to open, or "" for none. */
  link: string
  read_at: string | null
  created_at: string
}

export interface NotificationList {
  items: Notification[]
  unread: number
}

export interface Module {
  key: string
  label: string
  description: string
  enabled: boolean
}
