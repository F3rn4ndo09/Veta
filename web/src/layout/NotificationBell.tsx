// In-portal notices (spec v0.4.0 §5): a bell in the header with the unread
// count, polled every 60 s and when the tab becomes visible again. The
// panel lists the latest ten; opening one marks it read.
import { Bell, CheckCheck } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { api, type Notification, type NotificationList } from '../api'

const POLL_MS = 60_000

export function timeAgo(iso: string, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - new Date(iso).getTime()) / 1000))
  if (s < 60) return 'hace un momento'
  const m = Math.round(s / 60)
  if (m < 60) return `hace ${m} min`
  const h = Math.round(m / 60)
  if (h < 24) return `hace ${h} h`
  const d = Math.round(h / 24)
  return d === 1 ? 'ayer' : `hace ${d} días`
}

export function NotificationBell() {
  const navigate = useNavigate()
  const [data, setData] = useState<NotificationList>({ items: [], unread: 0 })
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  const box = useRef<HTMLDivElement>(null)

  const load = useCallback(async () => {
    try {
      setData(await api.quiet.get<NotificationList>('/notifications?limit=10'))
    } catch {
      // Keep the last list; the next poll retries.
    }
  }, [])

  useEffect(() => {
    void load()
    const t = window.setInterval(() => {
      if (document.visibilityState === 'visible') void load()
    }, POLL_MS)
    const onVisible = () => {
      if (document.visibilityState === 'visible') void load()
    }
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      window.clearInterval(t)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [load])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        button.current?.focus()
      }
    }
    const onDown = (e: MouseEvent) => {
      if (box.current && !box.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('mousedown', onDown)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('mousedown', onDown)
    }
  }, [open])

  async function readAll() {
    try {
      await api.post('/notifications/read-all')
      const now = new Date().toISOString()
      setData((d) => ({ unread: 0, items: d.items.map((n) => ({ ...n, read_at: n.read_at ?? now })) }))
    } catch {
      void load()
    }
  }

  async function openNotice(n: Notification) {
    setOpen(false)
    if (!n.read_at) {
      setData((d) => ({ unread: Math.max(0, d.unread - 1), items: d.items.map((x) => (x.id === n.id ? { ...x, read_at: new Date().toISOString() } : x)) }))
      api.quiet.post(`/notifications/${n.id}/read`).catch(() => {})
    }
    if (n.link) navigate(n.link)
  }

  const label = data.unread > 0 ? `Avisos: ${data.unread} sin leer` : 'Avisos'

  return (
    <div ref={box} className="relative">
      <button
        ref={button}
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls="panel-avisos"
        aria-label={label}
        title={label}
        onClick={() => setOpen((o) => !o)}
        className="press relative inline-flex size-11 cursor-pointer items-center justify-center rounded-full text-sub hover:bg-brand/10 hover:text-ink"
      >
        <Bell aria-hidden="true" className="size-5" strokeWidth={1.75} />
        {data.unread > 0 && (
          <span aria-hidden="true" className="absolute top-1.5 right-1.5 flex min-w-4.5 items-center justify-center rounded-full bg-brand-700 px-1 text-[10px] leading-4.5 font-medium text-light">
            {data.unread > 99 ? '99+' : data.unread}
          </span>
        )}
      </button>
      {open && (
        <div id="panel-avisos" role="dialog" aria-label="Avisos" className="pop glass-3 absolute top-full right-0 z-50 mt-2 flex w-[min(22rem,calc(100vw-1.5rem))] flex-col rounded-xl p-2">
          <div className="flex items-center justify-between gap-2 px-2 pt-1 pb-2">
            <p className="m-0 text-sm font-medium text-title">Avisos</p>
            {data.unread > 0 && (
              <button type="button" onClick={readAll} className="press inline-flex min-h-9 cursor-pointer items-center gap-1.5 rounded-md px-2 text-xs text-brand-ink hover:bg-brand/10">
                <CheckCheck aria-hidden="true" className="size-4" /> Marcar todas como leídas
              </button>
            )}
          </div>
          {data.items.length === 0 ? (
            <p className="m-0 px-3 py-6 text-center text-sm text-sub">No tiene avisos.</p>
          ) : (
            <ul className="m-0 flex max-h-96 list-none flex-col gap-0.5 overflow-y-auto p-0">
              {data.items.map((n) => (
                <li key={n.id}>
                  <button
                    type="button"
                    onClick={() => openNotice(n)}
                    className="press flex w-full cursor-pointer gap-3 rounded-md px-3 py-2.5 text-left hover:bg-brand/10"
                  >
                    <span aria-hidden="true" className={'mt-1.5 size-2 shrink-0 rounded-full ' + (n.read_at ? 'bg-transparent' : 'bg-brand-700')} />
                    <span className="flex min-w-0 flex-col gap-0.5">
                      <span className={'text-sm ' + (n.read_at ? 'text-sub' : 'font-medium text-ink')}>{n.title}</span>
                      {n.body && <span className="truncate text-xs text-sub">{n.body}</span>}
                      <span className="text-[11px] text-sub">{timeAgo(n.created_at)}{n.read_at ? '' : ' · sin leer'}</span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
          <div className="mt-1 border-t border-line pt-1">
            <Link to="/avisos" onClick={() => setOpen(false)} className="press flex min-h-10 items-center justify-center rounded-md text-xs text-brand-ink no-underline hover:bg-brand/10">
              Ver todos los avisos
            </Link>
          </div>
        </div>
      )}
    </div>
  )
}
