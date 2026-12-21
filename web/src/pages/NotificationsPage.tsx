// All of the user's notices (spec v0.4.0 §5), unread first filter optional.
import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router'
import { api, errorMessage, type NotificationList } from '../api'
import { Skeleton } from '../components/Loaders'
import { Alert, Button, Card, Checkbox, Empty, PageHeader } from '../components/ui'
import { timeAgo } from '../layout/NotificationBell'

export function NotificationsPage() {
  const [data, setData] = useState<NotificationList | null>(null)
  const [unreadOnly, setUnreadOnly] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    setError('')
    try {
      setData(await api.get<NotificationList>(`/notifications?limit=100${unreadOnly ? '&unread=true' : ''}`))
    } catch (e) {
      setError(errorMessage(e))
    }
  }, [unreadOnly])

  useEffect(() => {
    void load()
  }, [load])

  async function readAll() {
    setBusy(true)
    try {
      await api.post('/notifications/read-all')
      await load()
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy(false)
    }
  }

  async function markRead(id: number) {
    try {
      await api.post(`/notifications/${id}/read`)
      await load()
    } catch (e) {
      setError(errorMessage(e))
    }
  }

  return (
    <>
      <PageHeader eyebrow="Cuenta" title="Avisos" text="Lo que pasó con sus tickets y asignaciones. Los avisos leídos se borran a los 90 días.">
        {data && data.unread > 0 && <Button onClick={readAll} busy={busy}>Marcar todas como leídas</Button>}
      </PageHeader>
      {error && <Alert>{error}</Alert>}
      <Card
        title={data ? (data.unread === 1 ? '1 sin leer' : `${data.unread} sin leer`) : undefined}
        actions={<Checkbox label="Solo sin leer" checked={unreadOnly} onChange={(e) => setUnreadOnly(e.target.checked)} />}
      >
        {!data ? (
          <Skeleton rows={4} />
        ) : data.items.length === 0 ? (
          <Empty>{unreadOnly ? 'No tiene avisos sin leer.' : 'No tiene avisos.'}</Empty>
        ) : (
          <ul className="m-0 flex list-none flex-col divide-y divide-line p-0">
            {data.items.map((n) => (
              <li key={n.id} className="flex flex-wrap items-start gap-3 py-3">
                <span aria-hidden="true" className={'mt-1.5 size-2 shrink-0 rounded-full ' + (n.read_at ? 'bg-transparent' : 'bg-brand-700')} />
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  {n.link ? (
                    <Link to={n.link} onClick={() => !n.read_at && api.quiet.post(`/notifications/${n.id}/read`).catch(() => {})} className={'text-sm ' + (n.read_at ? 'text-sub' : 'font-medium')}>
                      {n.title}
                    </Link>
                  ) : (
                    <span className={'text-sm ' + (n.read_at ? 'text-sub' : 'font-medium text-ink')}>{n.title}</span>
                  )}
                  {n.body && <span className="text-[13px] text-sub">{n.body}</span>}
                  <span className="text-xs text-sub">{timeAgo(n.created_at)}</span>
                </div>
                {!n.read_at && <Button className="min-h-9 text-xs" onClick={() => markRead(n.id)}>Marcar leída</Button>}
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  )
}
