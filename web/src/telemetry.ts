// Browser error reporting (spec v0.4.0 §8): uncaught errors and unhandled
// promise rejections go to Gestión TIC › Errores del sistema. At most five
// reports a minute leave the browser; the server limits too.
import { api } from './api'

const MAX_PER_MIN = 5
const sent: number[] = []

function clip(s: string, n: number) {
  return s.length > n ? s.slice(0, n) : s
}

export function report(message: string, stack = '', now = Date.now()): boolean {
  while (sent.length && now - sent[0] > 60_000) sent.shift()
  if (sent.length >= MAX_PER_MIN || !message.trim()) return false
  sent.push(now)
  api.quiet
    .post('/telemetry/client-errors', { message: clip(message, 500), stack: clip(stack, 4000), path: window.location.pathname })
    .catch(() => {})
  return true
}

let installed = false

export function installErrorReporting() {
  if (installed) return
  installed = true
  window.addEventListener('error', (e) => {
    report(e.message || String(e.error), e.error instanceof Error ? (e.error.stack ?? '') : `${e.filename}:${e.lineno}:${e.colno}`)
  })
  window.addEventListener('unhandledrejection', (e) => {
    const r: unknown = e.reason
    // API errors are already handled (and logged server-side) by the pages.
    if (r instanceof Error && r.name === 'ApiError') return
    report(r instanceof Error ? r.message : String(r), r instanceof Error ? (r.stack ?? '') : '')
  })
}
