// Sidebar navigation. Every module of the spec is declared here; modules of
// future phases carry enabled:false and are never shown. Groups follow the
// SIGEBOS layout (spec v0.3.0 §7.2); the v0.4.0+ modules are option A.
import {
  CalendarClock, CalendarDays, Calculator, Contact, FileText, Gauge, Hammer, Headset, History, Landmark,
  LayoutDashboard, LifeBuoy, type LucideIcon, Megaphone, MonitorSmartphone, Package, PencilRuler, Plug, Receipt,
  Server, ShoppingBag, ShoppingCart, Store, UserCog, Users, Wallet, Warehouse,
} from 'lucide-react'

export interface NavItem {
  label: string
  path: string
  /** Permission key needed to see the item; null means any signed-in user. */
  permission: string | null
  enabled: boolean
  icon: LucideIcon
  /** Other paths for which this item is the active one. */
  also?: string[]
  /** Short description for the dashboard's quick access cards. */
  description?: string
  /** Shown instead, at its own path, to users who lack permission but hold this one. */
  fallback?: { permission: string; path: string }
}

export interface NavGroup {
  /** Empty for the untitled top group (Panel principal). */
  label: string
  items: NavItem[]
}

const future = (label: string, path: string, permission: string, icon: LucideIcon): NavItem => ({ label, path, permission, enabled: false, icon })

export const NAV: NavGroup[] = [
  {
    label: '',
    items: [
      { label: 'Panel principal', path: '/', permission: null, enabled: true, icon: LayoutDashboard },
      future('Panel gerencial', '/gerencia', 'gerencia.panel.ver', Gauge),
      future('Agenda', '/agenda', 'comercial.agenda.ver', CalendarDays),
    ],
  },
  {
    label: 'Comercial',
    items: [
      future('CRM y clientes', '/crm', 'comercial.crm.ver', Users),
      future('Cotizaciones', '/cotizaciones', 'comercial.cotizaciones.ver', FileText),
      future('Pedidos', '/pedidos', 'comercial.pedidos.ver', ShoppingBag),
      future('Proyectos Diseño 360', '/proyectos', 'comercial.proyectos.ver', PencilRuler),
      {
        label: 'Terceros', path: '/terceros', permission: 'core.terceros.ver', enabled: true, icon: Contact,
        description: 'Clientes, proveedores y empleados con su documento y DV.',
      },
    ],
  },
  {
    label: 'Servicio',
    items: [
      future('Mesa de ayuda', '/mesa-de-ayuda', 'servicio.mesa.ver', LifeBuoy),
      future('Atención al cliente', '/atencion', 'servicio.pqr.ver', Headset),
      future('Comunicaciones', '/comunicaciones', 'servicio.comunicaciones.ver', Megaphone),
    ],
  },
  {
    label: 'Operación',
    items: [
      {
        label: 'Catálogo e inventario', path: '/catalogo', permission: 'operacion.catalogo.ver', enabled: true, icon: Package, also: ['/inventario'],
        fallback: { permission: 'operacion.inventario.ver', path: '/inventario' },
        description: 'Productos con SKU, precios e imágenes; existencias, ajustes, traslados y kardex.',
      },
      future('Fabricación', '/fabricacion', 'operacion.fabricacion.ver', Hammer),
      future('Compras', '/compras', 'operacion.compras.ver', ShoppingCart),
    ],
  },
  {
    label: 'Finanzas',
    items: [
      future('Contabilidad', '/contabilidad', 'finanzas.contabilidad.ver', Calculator),
      future('Facturación DIAN', '/facturacion', 'finanzas.facturacion.ver', Receipt),
      future('Nómina', '/nomina', 'finanzas.nomina.ver', Wallet),
      future('Tesorería', '/tesoreria', 'finanzas.tesoreria.ver', Landmark),
    ],
  },
  {
    label: 'Gestión TIC',
    items: [
      {
        label: 'Usuarios y roles', path: '/usuarios', permission: 'sistema.usuarios.ver', enabled: true, icon: UserCog, also: ['/roles'],
        fallback: { permission: 'sistema.roles.ver', path: '/roles' },
        description: 'Cuentas del equipo, roles por sede y permisos.',
      },
      {
        label: 'Bitácora', path: '/bitacora', permission: 'sistema.auditoria.ver', enabled: true, icon: History,
        description: 'Quién cambió qué, cuándo y desde dónde.',
      },
      {
        label: 'Integraciones', path: '/integraciones', permission: 'sistema.integraciones.ver', enabled: true, icon: Plug,
        description: 'Tokens de servicio para la web pública (veta-public).',
      },
      future('Inventario tecnológico', '/tic/inventario', 'tic.inventario.ver', MonitorSmartphone),
      future('Cronograma TIC', '/tic/cronograma', 'tic.cronograma.ver', CalendarClock),
      future('Servidores TIC', '/tic/servidores', 'tic.servidores.ver', Server),
    ],
  },
  {
    label: 'Configuración',
    items: [
      {
        label: 'Sedes', path: '/sedes', permission: 'core.sedes.ver', enabled: true, icon: Store,
        description: 'Showrooms y bodegas: Barranquilla y Bogotá.',
      },
      {
        label: 'Bodegas', path: '/bodegas', permission: 'core.bodegas.ver', enabled: true, icon: Warehouse,
        description: 'Bodegas de cada sede para existencias y traslados.',
      },
    ],
  },
]

/**
 * Keeps the enabled items the user may see and drops groups left empty. An
 * item the user lacks permission for is still shown, pointing at its
 * fallback path, when they hold the fallback's permission.
 */
export function visibleNav(nav: NavGroup[], permissions: string[]): NavGroup[] {
  const has = new Set(permissions)
  const resolve = (i: NavItem): NavItem | null => {
    if (!i.enabled) return null
    if (i.permission === null || has.has(i.permission)) return i
    if (i.fallback && has.has(i.fallback.permission)) {
      return { ...i, path: i.fallback.path, permission: i.fallback.permission, also: [i.path, ...(i.also ?? [])] }
    }
    return null
  }
  return nav
    .map((g) => ({ ...g, items: g.items.map(resolve).filter((i): i is NavItem => i !== null) }))
    .filter((g) => g.items.length > 0)
}

/** Whether item is the active one for pathname. */
export function isActive(item: NavItem, pathname: string): boolean {
  const paths = [item.path, ...(item.also ?? [])]
  return paths.some((p) => (p === '/' ? pathname === '/' : pathname === p || pathname.startsWith(p + '/')))
}
