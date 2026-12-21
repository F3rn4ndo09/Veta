// Brand loaders (spec v0.3.0 §6). The SUPELLEX wordmark in Playfair is the
// logo: its stroke draws in, fills, then breathes while the wait goes on.
// Animations live in styles.css; reduced motion shows the mark still.

const join = (...c: (string | false | undefined)[]) => c.filter(Boolean).join(' ')

/** The wordmark as SVG text. Replace the <text> with the official vector logo when it exists. */
export function LogoMark({ className, animate = false }: { className?: string; animate?: boolean }) {
  return (
    <svg
      viewBox="0 0 300 40"
      aria-hidden="true"
      focusable="false"
      className={join(animate ? 'logo-draw logo-breathe' : 'logo-static', className)}
    >
      <text
        x="150"
        y="31"
        textAnchor="middle"
        fontFamily="Playfair, serif"
        fontSize="30"
        textLength="292"
        lengthAdjust="spacing"
      >
        SUPELLEX
      </text>
    </svg>
  )
}

/** The «S» monogram for small waits (busy buttons). */
export function Monogram({ className, animate = true }: { className?: string; animate?: boolean }) {
  return (
    <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false" className={join(animate && 'monogram', 'size-4 shrink-0', className)}>
      <circle cx="10" cy="10" r="9" fill="none" stroke="currentColor" strokeWidth="1.2" />
      <text x="10" y="14.2" textAnchor="middle" fontFamily="Playfair, serif" fontSize="12" fill="currentColor">S</text>
    </svg>
  )
}

/** Full-page or block wait: animated wordmark plus a visible label. */
export function LogoLoader({ full = false, label = 'Cargando…' }: { full?: boolean; label?: string }) {
  return (
    <div
      role="status"
      className={join(
        'flex flex-col items-center justify-center gap-4 text-brand-ink',
        full ? 'min-h-[60dvh] p-10' : 'py-12',
      )}
    >
      <LogoMark animate className={full ? 'w-72 max-w-[80vw]' : 'w-48'} />
      <span className="text-xs tracking-[0.3em] text-sub uppercase">{label}</span>
    </div>
  )
}

const widths = ['w-11/12', 'w-9/12', 'w-10/12', 'w-8/12', 'w-7/12']

/** Rows that stand in for a list or table while it loads. */
export function Skeleton({ rows = 5 }: { rows?: number }) {
  return (
    <div role="status" className="flex flex-col gap-3 py-2">
      <span className="sr-only">Cargando…</span>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} data-testid="skeleton-row" className="flex items-center gap-4" aria-hidden="true">
          <div className="skeleton h-4 w-1/5" />
          <div className={join('skeleton h-4', widths[i % widths.length])} />
        </div>
      ))}
    </div>
  )
}
