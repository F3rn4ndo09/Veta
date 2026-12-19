export function Brand({ className = '' }: { className?: string }) {
  return (
    <div className={'flex flex-col gap-0.5 ' + className}>
      <span className="font-serif text-[26px] leading-tight tracking-[0.18em] text-light">SUPELLEX</span>
      <span className="text-[11px] tracking-[0.42em] text-muted">HOME · PORTAL</span>
    </div>
  )
}

/** Black brand column + content column used by the sign-in screens. */
export function AuthLayout({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex min-h-screen flex-col bg-soft md:flex-row">
      <aside className="flex flex-col justify-between gap-6 bg-dark px-8 py-8 md:w-[360px] md:py-12">
        <Brand />
        <p className="m-0 hidden max-w-[260px] font-serif text-2xl leading-snug text-light md:block">
          Portal interno de gestión
        </p>
      </aside>
      <main className="flex flex-1 items-start justify-center px-5 py-10 md:items-center md:px-10">
        <div className="w-full max-w-[440px] rounded-lg bg-white p-7 md:p-9">{children}</div>
      </main>
    </div>
  )
}
