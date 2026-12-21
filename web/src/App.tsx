import { useEffect, type ReactNode } from 'react'
import { BrowserRouter, Navigate, Route, Routes, useNavigate } from 'react-router'
import { configureApi } from './api'
import { LoginPage } from './auth/LoginPage'
import { MfaEnrollPage, MfaVerifyPage } from './auth/MfaPage'
import { SessionProvider, useSession } from './auth/session'
import { AppShell } from './layout/AppShell'
import { AuditPage } from './pages/AuditPage'
import { BodegasPage } from './pages/BodegasPage'
import { IntegrationsPage } from './pages/IntegrationsPage'
import { CatalogPage } from './pages/catalog/CatalogPage'
import { CategoriesPage } from './pages/catalog/CategoriesPage'
import { ProductPage } from './pages/catalog/ProductPage'
import { AdjustmentsPage } from './pages/inventory/AdjustmentsPage'
import { InitialBalancesPage } from './pages/inventory/InitialBalancesPage'
import { KardexPage } from './pages/inventory/KardexPage'
import { StockPage } from './pages/inventory/StockPage'
import { TransfersPage } from './pages/inventory/TransfersPage'
import { ValuationPage } from './pages/inventory/ValuationPage'
import { ChangePasswordPage } from './pages/ChangePasswordPage'
import { Dashboard } from './pages/Dashboard'
import { NotificationsPage } from './pages/NotificationsPage'
import { AccountPage } from './pages/account/AccountPage'
import { BackupsPage } from './pages/tic/BackupsPage'
import { ErrorsPage } from './pages/tic/ErrorsPage'
import { ModulesPage } from './pages/tic/ModulesPage'
import { PerformancePage } from './pages/tic/PerformancePage'
import { SettingsPage } from './pages/tic/SettingsPage'
import { NewTicketPage } from './pages/helpdesk/NewTicketPage'
import { TicketPage } from './pages/helpdesk/TicketPage'
import { TicketsPage } from './pages/helpdesk/TicketsPage'
import { RolesPage } from './pages/RolesPage'
import { SedesPage } from './pages/SedesPage'
import { TercerosPage } from './pages/TercerosPage'
import { UsersPage } from './pages/UsersPage'
import { LogoLoader } from './components/Loaders'

/** Paths where a 401 is expected and must not bounce the user to /login. */
const PUBLIC_PATHS = ['/login', '/mfa']

function ApiBridge() {
  const navigate = useNavigate()
  const { clear } = useSession()
  useEffect(() => {
    configureApi({
      onUnauthenticated: () => {
        if (PUBLIC_PATHS.includes(window.location.pathname)) return
        clear()
        navigate('/login', { replace: true })
      },
      onMfaEnrollment: () => navigate('/mfa/enroll', { replace: true }),
    })
  }, [navigate, clear])
  return null
}

function Loading() {
  return <LogoLoader full />
}

function RequireSession({ children, allowEnrollment = false }: { children: ReactNode; allowEnrollment?: boolean }) {
  const { me } = useSession()
  if (me === undefined) return <Loading />
  if (me === null) return <Navigate to="/login" replace />
  if (me.mfa_enrollment_required && !allowEnrollment) return <Navigate to="/mfa/enroll" replace />
  return <>{children}</>
}

/** Renders children when the user holds the permission (or any of a list). */
function RequirePermission({ permission, children }: { permission: string | string[]; children: ReactNode }) {
  const { can } = useSession()
  const any = Array.isArray(permission) ? permission : [permission]
  if (!any.some((p) => can(p))) {
    return (
      <section className="rounded-2xl glass-1 p-6">
        <h1 className="m-0 font-serif text-2xl font-medium">Sin acceso</h1>
        <p className="mt-2 mb-0 text-sm text-sub">No tiene permiso para ver esta sección. Si lo necesita, pídalo a un administrador del sistema.</p>
      </section>
    )
  }
  return <>{children}</>
}

function PublicOnly({ children }: { children: ReactNode }) {
  const { me } = useSession()
  if (me === undefined) return <Loading />
  if (me) return <Navigate to="/" replace />
  return <>{children}</>
}

function AppRoutes() {
  const { refresh } = useSession()
  return (
    <>
      <ApiBridge />
      <Routes>
        <Route path="/login" element={<PublicOnly><LoginPage onLoggedIn={refresh} /></PublicOnly>} />
        <Route path="/mfa" element={<MfaVerifyPage onDone={refresh} />} />
        <Route path="/mfa/enroll" element={<RequireSession allowEnrollment><MfaEnrollPage onDone={refresh} /></RequireSession>} />
        <Route element={<RequireSession><AppShell /></RequireSession>}>
          <Route index element={<Dashboard />} />
          <Route path="cuenta" element={<AccountPage />} />
          <Route path="cuenta/contrasena" element={<ChangePasswordPage />} />
          <Route path="avisos" element={<NotificationsPage />} />
          <Route path="mesa-de-ayuda" element={<TicketsPage />} />
          <Route path="mesa-de-ayuda/nuevo" element={<NewTicketPage />} />
          <Route path="mesa-de-ayuda/:code" element={<TicketPage />} />
          <Route path="usuarios" element={<RequirePermission permission="sistema.usuarios.ver"><UsersPage /></RequirePermission>} />
          <Route path="roles" element={<RequirePermission permission="sistema.roles.ver"><RolesPage /></RequirePermission>} />
          <Route path="sedes" element={<RequirePermission permission="core.sedes.ver"><SedesPage /></RequirePermission>} />
          <Route path="bodegas" element={<RequirePermission permission="core.bodegas.ver"><BodegasPage /></RequirePermission>} />
          <Route path="integraciones" element={<RequirePermission permission="sistema.integraciones.ver"><IntegrationsPage /></RequirePermission>} />
          <Route path="terceros" element={<RequirePermission permission="core.terceros.ver"><TercerosPage /></RequirePermission>} />
          <Route path="catalogo" element={<RequirePermission permission="operacion.catalogo.ver"><CatalogPage /></RequirePermission>} />
          <Route path="catalogo/nuevo" element={<RequirePermission permission="operacion.catalogo.ver"><ProductPage /></RequirePermission>} />
          <Route path="catalogo/categorias" element={<RequirePermission permission="operacion.catalogo.ver"><CategoriesPage /></RequirePermission>} />
          <Route path="catalogo/:id" element={<RequirePermission permission="operacion.catalogo.ver"><ProductPage /></RequirePermission>} />
          <Route path="inventario" element={<RequirePermission permission="operacion.inventario.ver"><StockPage /></RequirePermission>} />
          <Route path="inventario/kardex" element={<RequirePermission permission="operacion.inventario.ver"><KardexPage /></RequirePermission>} />
          <Route path="inventario/ajustes" element={<RequirePermission permission="operacion.inventario.ver"><AdjustmentsPage /></RequirePermission>} />
          <Route path="inventario/traslados" element={<RequirePermission permission="operacion.inventario.ver"><TransfersPage /></RequirePermission>} />
          <Route path="inventario/saldos-iniciales" element={<RequirePermission permission="operacion.inventario.ajustar"><InitialBalancesPage /></RequirePermission>} />
          <Route path="inventario/valorizacion" element={<RequirePermission permission="operacion.catalogo.costos"><ValuationPage /></RequirePermission>} />
          <Route path="bitacora" element={<RequirePermission permission="sistema.auditoria.ver"><AuditPage /></RequirePermission>} />
          <Route path="tic/modulos" element={<RequirePermission permission="sistema.modulos.editar"><ModulesPage /></RequirePermission>} />
          <Route path="tic/configuracion" element={<RequirePermission permission={['sistema.configuracion.editar', 'servicio.mesa.configurar']}><SettingsPage /></RequirePermission>} />
          <Route path="tic/errores" element={<RequirePermission permission="sistema.errores.ver"><ErrorsPage /></RequirePermission>} />
          <Route path="tic/rendimiento" element={<RequirePermission permission="sistema.rendimiento.ver"><PerformancePage /></RequirePermission>} />
          <Route path="tic/respaldos" element={<RequirePermission permission="sistema.respaldos.ver"><BackupsPage /></RequirePermission>} />
          <Route path="*" element={<section className="rounded-2xl glass-1 p-6"><h1 className="m-0 font-serif text-2xl font-medium">Página no encontrada</h1></section>} />
        </Route>
      </Routes>
    </>
  )
}

export function App() {
  return (
    <BrowserRouter>
      <SessionProvider>
        <AppRoutes />
      </SessionProvider>
    </BrowserRouter>
  )
}
