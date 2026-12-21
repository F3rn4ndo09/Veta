// Catches render errors of a page (spec v0.4.0 §8): reports them to
// Errores del sistema and shows a way back instead of a blank screen. The
// app uses <Routes>, not a data router, so this stands in for errorElement.
import { Component, type ErrorInfo, type ReactNode } from 'react'
import { report } from '../telemetry'

interface State {
  failed: boolean
}

export class ErrorBoundary extends Component<{ children: ReactNode; resetKey?: string }, State> {
  state: State = { failed: false }

  static getDerivedStateFromError(): State {
    return { failed: true }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    report(error.message || String(error), (error.stack ?? '') + (info.componentStack ?? ''))
  }

  componentDidUpdate(prev: { resetKey?: string }) {
    if (this.state.failed && prev.resetKey !== this.props.resetKey) this.setState({ failed: false })
  }

  render() {
    if (!this.state.failed) return this.props.children
    return (
      <section role="alert" className="glass-1 rounded-2xl p-6">
        <h1 className="m-0 font-serif text-2xl font-medium">Algo salió mal en esta página</h1>
        <p className="mt-2 mb-4 text-sm text-sub">El error quedó registrado para el equipo de TI. Recargue la página o vuelva al inicio.</p>
        <div className="flex flex-wrap gap-3">
          <button type="button" onClick={() => window.location.reload()} className="press min-h-11 cursor-pointer rounded-md bg-brand-700 px-4 text-sm text-light">Recargar</button>
          <a href="/" className="inline-flex min-h-11 items-center px-3 text-sm">Ir al inicio</a>
        </div>
      </section>
    )
  }
}
