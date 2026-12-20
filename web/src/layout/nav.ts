// Sidebar navigation. Every module of the spec is declared here; modules of
// future phases carry enabled:false and are never shown.

export interface NavItem {
  label: string
  path: string
  /** Permission key needed to see the item; null means any signed-in user. */
  permission: string | null
  enabled: boolean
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

const future = (label: string, path: string, permission: string): NavItem => ({ label, path, permission, enabled: false })

export const NAV: NavGroup[] = [
  {
    label: '',
    items: [
      { label: 'Panel principal', path: '/', permission: null, enabled: true },
      future('Agenda', '/agenda', 'comercial.agenda.ver'),
    ],
  },
  {
    label: 'Comercial',
    items: [
      future('CRM y clientes', '/crm', 'comercial.crm.ver'),
      future('Cotizaciones', '/cotizaciones', 'comercial.cotizaciones.ver'),
      future('Pedidos', '/pedidos', 'comercial.pedidos.ver'),
      future('Proyectos Diseño 360', '/proyectos', 'comercial.proyectos.ver'),
      {
        label: 'Terceros', path: '/terceros', permission: 'core.terceros.ver', enabled: true,
        description: 'Clientes, proveedores y empleados con su documento y DV.',
      },
    ],
  },
  {
    label: 'Operación',
    items: [
      {
        label: 'Catálogo e inventario', path: '/catalogo', permission: 'operacion.catalogo.ver', enabled: true, also: ['/inventario'],
        fallback: { permission: 'operacion.inventario.ver', path: '/inventario' },
        description: 'Productos con SKU, precios e imágenes; existencias, ajustes, traslados y kardex.',
      },
      future('Fabricación', '/fabricacion', 'operacion.fabricacion.ver'),
      future('Compras', '/compras', 'operacion.compras.ver'),
    ],
  },
  {
    label: 'Finanzas',
    items: [
      future('Contabilidad', '/contabilidad', 'finanzas.contabilidad.ver'),
      future('Facturación DIAN', '/facturacion', 'finanzas.facturacion.ver'),
      future('Nómina', '/nomina', 'finanzas.nomina.ver'),
      future('Tesorería', '/tesoreria', 'finanzas.tesoreria.ver'),
    ],
  },
  {
    label: 'Sistema',
    items: [
      {
        label: 'Usuarios y roles', path: '/usuarios', permission: 'sistema.usuarios.ver', enabled: true, also: ['/roles'],
        fallback: { permission: 'sistema.roles.ver', path: '/roles' },
        description: 'Cuentas del equipo, roles por sede y permisos.',
      },
      {
        label: 'Bitácora', path: '/bitacora', permission: 'sistema.auditoria.ver', enabled: true,
        description: 'Quién cambió qué, cuándo y desde dónde.',
      },
      {
        label: 'Integraciones', path: '/integraciones', permission: 'sistema.integraciones.ver', enabled: true,
        description: 'Tokens de servicio para la web pública (veta-public).',
      },
    ],
  },
  {
    label: 'Configuración',
    items: [
      {
        label: 'Sedes', path: '/sedes', permission: 'core.sedes.ver', enabled: true,
        description: 'Showrooms y bodegas: Barranquilla y Bogotá.',
      },
      {
        label: 'Bodegas', path: '/bodegas', permission: 'core.bodegas.ver', enabled: true,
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
