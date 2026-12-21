import { LogoMark } from './Loaders'

export function Brand({ className = '' }: { className?: string }) {
  return (
    <div className={'flex flex-col gap-1.5 ' + className}>
      <LogoMark animate className="w-48 text-light" />
      <span className="text-[11px] tracking-[0.42em] text-muted">HOME · PORTAL</span>
    </div>
  )
}

/** Sign-in screens: dark glass brand panel with the animated wordmark and a glass form card (spec v0.3.0 §7.4). */
export function AuthLayout({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex min-h-dvh flex-col md:flex-row">
      <aside className="glass-nav flex flex-col justify-between gap-6 px-8 py-8 md:w-[380px] md:py-12">
        <Brand />
        <p className="m-0 hidden max-w-[260px] font-serif text-2xl leading-snug text-light md:block">
          Portal interno de gestión
        </p>
      </aside>
      <main className="stagger flex flex-1 items-start justify-center px-5 py-10 md:items-center md:px-10">
        <div className="glass-1 w-full max-w-[440px] rounded-3xl p-7 md:p-9">{children}</div>
      </main>
    </div>
  )
}
