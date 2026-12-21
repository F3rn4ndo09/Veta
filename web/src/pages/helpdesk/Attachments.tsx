// Screenshot picker shared by the new-ticket form and the comment box:
// images up to 10 MiB, at most five, uploaded at once to /helpdesk/uploads.
import { ImagePlus, X } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import { api, errorMessage } from '../../api'
import { MAX_ATTACHMENTS } from './api'

export interface Uploaded {
  sha256: string
  name: string
}

const TYPES = 'image/jpeg,image/png,image/webp'
const MAX_BYTES = 10 << 20

export function AttachmentPicker({ value, onChange, label = 'Capturas' }: { value: Uploaded[]; onChange: (v: Uploaded[]) => void; label?: string }) {
  const id = useId()
  const input = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function add(files: FileList | null) {
    if (!files?.length) return
    setError('')
    const room = MAX_ATTACHMENTS - value.length
    const picked = Array.from(files).slice(0, room)
    if (files.length > room) setError(`Máximo ${MAX_ATTACHMENTS} imágenes.`)
    setBusy(true)
    const next = [...value]
    for (const f of picked) {
      if (!TYPES.split(',').includes(f.type)) {
        setError('Solo imágenes JPG, PNG o WebP.')
        continue
      }
      if (f.size > MAX_BYTES) {
        setError(`«${f.name}» pesa más de 10 MB.`)
        continue
      }
      try {
        const r = await api.upload<{ sha256: string }>('/helpdesk/uploads', f)
        if (!next.some((u) => u.sha256 === r.sha256)) next.push({ sha256: r.sha256, name: f.name })
      } catch (e) {
        setError(errorMessage(e))
      }
    }
    onChange(next)
    setBusy(false)
    if (input.current) input.current.value = ''
  }

  return (
    <div className="flex flex-col gap-2">
      <span className="text-sm text-ink" id={id + '-l'}>{label} <span className="text-sub">(opcional, hasta {MAX_ATTACHMENTS})</span></span>
      {value.length > 0 && (
        <ul aria-labelledby={id + '-l'} className="m-0 flex list-none flex-wrap gap-2 p-0">
          {value.map((u) => (
            <li key={u.sha256} className="flex min-h-9 items-center gap-1.5 rounded-full bg-surface-2 pr-1 pl-3 text-xs text-ink">
              <span className="max-w-48 truncate">{u.name}</span>
              <button
                type="button"
                aria-label={`Quitar ${u.name}`}
                onClick={() => onChange(value.filter((x) => x.sha256 !== u.sha256))}
                className="press inline-flex size-7 cursor-pointer items-center justify-center rounded-full text-sub hover:bg-brand/10 hover:text-ink"
              >
                <X aria-hidden="true" className="size-3.5" />
              </button>
            </li>
          ))}
        </ul>
      )}
      {value.length < MAX_ATTACHMENTS && (
        <label htmlFor={id} className={'press inline-flex min-h-11 w-fit cursor-pointer items-center gap-2 rounded-md border border-dashed border-field px-3 text-sm text-sub hover:border-brand hover:text-brand-ink' + (busy ? ' opacity-60' : '')}>
          <ImagePlus aria-hidden="true" className="size-4" /> {busy ? 'Subiendo…' : 'Adjuntar imágenes'}
          <input ref={input} id={id} type="file" accept={TYPES} multiple disabled={busy} className="sr-only" onChange={(e) => add(e.target.files)} />
        </label>
      )}
      {error && <p role="alert" className="m-0 text-xs text-danger">{error}</p>}
    </div>
  )
}
