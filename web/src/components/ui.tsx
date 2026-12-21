// Small building blocks shared by the pages. Tailwind classes only: the CSP
// (style-src 'self') forbids inline style attributes.
import { useId, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes } from 'react'
import { Monogram } from './Loaders'

const join = (...c: (string | false | undefined)[]) => c.filter(Boolean).join(' ')

/** Screen header (SIGEBOS pattern): eyebrow, title, optional text and the actions, primary first. */
export function PageHeader({ eyebrow, title, text, children }: { eyebrow?: string; title: string; text?: string; children?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-4">
      <div className="flex max-w-[68ch] flex-col gap-1.5">
        {eyebrow && <span className="text-xs tracking-[0.16em] text-brand-ink uppercase">{eyebrow}</span>}
        <h1 className="m-0 font-serif text-4xl leading-tight font-medium text-balance text-title md:text-[44px]">{title}</h1>
        {text && <p className="m-0 text-sm text-sub">{text}</p>}
      </div>
      {children && <div className="flex flex-wrap gap-3">{children}</div>}
    </div>
  )
}

export function Card({ title, actions, children, className }: { title?: string; actions?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={join('glass-1 flex flex-col gap-4 rounded-2xl p-6', className)}>
      {(title || actions) && (
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          {title && <h2 className="m-0 font-serif text-[22px] font-medium">{title}</h2>}
          {actions}
        </div>
      )}
      {children}
    </section>
  )
}

type Variant = 'primary' | 'secondary' | 'danger'
const variants: Record<Variant, string> = {
  primary: 'border-transparent bg-brand text-white hover:bg-brand-600',
  secondary: 'border-field bg-surface/70 text-brand-ink hover:border-brand',
  danger: 'border-danger/60 bg-surface/70 text-danger hover:bg-danger/10',
}

/** busy: locks the button (no double submit), sets aria-busy and shows the breathing monogram. */
export function Button({ variant = 'secondary', className, busy = false, disabled, children, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: Variant; busy?: boolean }) {
  return (
    <button
      type="button"
      {...rest}
      disabled={disabled || busy}
      aria-busy={busy ? true : undefined}
      className={join(
        'press inline-flex min-h-11 cursor-pointer items-center justify-center gap-2 rounded-md border px-4 text-[13px] font-medium disabled:cursor-not-allowed disabled:opacity-60 aria-busy:cursor-progress aria-busy:opacity-80',
        variants[variant],
        className,
      )}
    >
      {busy && <Monogram />}
      {children}
    </button>
  )
}

const control = 'min-h-11 w-full rounded-md border border-field bg-surface px-3.5 text-sm text-ink focus:border-brand aria-[invalid=true]:border-danger'

interface FieldProps {
  label: string
  error?: string
  hint?: string
}

export function TextField({ label, error, hint, className, ...rest }: InputHTMLAttributes<HTMLInputElement> & FieldProps) {
  const id = useId()
  const msgId = id + '-msg'
  return (
    <div className={join('flex flex-col gap-1', className)}>
      <label htmlFor={id} className="text-xs text-sub">{label}</label>
      <input id={id} aria-invalid={error ? true : undefined} aria-describedby={error || hint ? msgId : undefined} className={control} {...rest} />
      {(error || hint) && (
        <span id={msgId} className={join('text-xs', error ? 'text-danger' : 'text-sub')}>{error ?? hint}</span>
      )}
    </div>
  )
}

export function SelectField({ label, error, hint, className, children, ...rest }: SelectHTMLAttributes<HTMLSelectElement> & FieldProps) {
  const id = useId()
  const msgId = id + '-msg'
  return (
    <div className={join('flex flex-col gap-1', className)}>
      <label htmlFor={id} className="text-xs text-sub">{label}</label>
      <select id={id} aria-invalid={error ? true : undefined} aria-describedby={error || hint ? msgId : undefined} className={control} {...rest}>
        {children}
      </select>
      {(error || hint) && (
        <span id={msgId} className={join('text-xs', error ? 'text-danger' : 'text-sub')}>{error ?? hint}</span>
      )}
    </div>
  )
}

export function Checkbox({ label, className, ...rest }: InputHTMLAttributes<HTMLInputElement> & { label: string }) {
  return (
    <label className={join('inline-flex min-h-11 cursor-pointer items-center gap-2.5 text-sm', className)}>
      <input type="checkbox" className="size-5 accent-brand" {...rest} />
      {label}
    </label>
  )
}

export function Alert({ children, tone = 'error' }: { children: ReactNode; tone?: 'error' | 'info' | 'success' }) {
  const tones = {
    error: 'border-danger/30 bg-danger/5 text-danger',
    info: 'border-line bg-surface-2 text-brand-ink',
    success: 'border-ok/30 bg-ok/5 text-ok',
  }
  return (
    <div role={tone === 'error' ? 'alert' : 'status'} className={join('rounded-md border px-4 py-3 text-sm', tones[tone])}>
      {children}
    </div>
  )
}

export function Badge({ children, tone = 'neutral' }: { children: ReactNode; tone?: 'neutral' | 'strong' | 'soft' }) {
  const tones = { neutral: 'bg-brand-50 text-brand-700', strong: 'bg-brand-600 text-white', soft: 'bg-surface-2 text-brand-ink' }
  return <span className={join('inline-block rounded-full px-2.5 py-1 text-xs whitespace-nowrap', tones[tone])}>{children}</span>
}

/** Previous/next pager for offset-based lists. */
export function Pager({ offset, limit, total, onChange }: { offset: number; limit: number; total: number; onChange: (offset: number) => void }) {
  if (total <= limit && offset === 0) return <p className="m-0 text-xs text-sub">{total} {total === 1 ? 'registro' : 'registros'}</p>
  const from = total === 0 ? 0 : offset + 1
  const to = Math.min(offset + limit, total)
  return (
    <nav aria-label="Paginación" className="flex flex-wrap items-center justify-between gap-3">
      <p className="m-0 text-xs text-sub">{from}–{to} de {total}</p>
      <div className="flex gap-2">
        <Button disabled={offset === 0} onClick={() => onChange(Math.max(0, offset - limit))}>Anterior</Button>
        <Button disabled={offset + limit >= total} onClick={() => onChange(offset + limit)}>Siguiente</Button>
      </div>
    </nav>
  )
}

/** Wraps a table so it scrolls horizontally on narrow screens. */
export function TableWrap({ children }: { children: ReactNode }) {
  return <div className="relative -mx-2 overflow-x-auto px-2">{children}</div>
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="m-0 py-6 text-center text-sm text-sub">{children}</p>
}

/** Field-level errors: the API reports validation errors with the field name as code. */
export function fieldError(err: { code: string; message: string } | null, field: string): string | undefined {
  return err && err.code === field ? err.message : undefined
}
