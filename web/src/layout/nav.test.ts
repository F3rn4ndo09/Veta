import { describe, expect, it } from 'vitest'
import { isActive, NAV, visibleNav } from './nav'

const ALL = [
  'sistema.usuarios.ver', 'sistema.usuarios.crear', 'sistema.usuarios.editar', 'sistema.usuarios.desactivar',
  'sistema.roles.ver', 'sistema.roles.editar', 'sistema.auditoria.ver',
  'core.sedes.ver', 'core.sedes.crear', 'core.sedes.editar',
  'core.terceros.ver', 'core.terceros.crear', 'core.terceros.editar', 'core.terceros.exportar',
]

const labels = (groups: ReturnType<typeof visibleNav>) => groups.flatMap((g) => g.items.map((i) => i.label))

describe('visibleNav', () => {
  it('hides items without permission and empty groups', () => {
    const groups = visibleNav(NAV, ['core.sedes.ver'])
    // "Panel principal" needs no permission and always stays; besides it,
    // exactly one permission-gated group remains, holding only "Sedes".
    const gated = groups.filter((g) => g.items.some((i) => i.permission !== null))
    // Besides it, Mesa de ayuda and the Cuenta group are open to everyone.
    expect(gated).toHaveLength(1)
    expect(gated[0].items.map((i) => i.label)).toEqual(['Sedes'])
    expect(labels(groups)).toEqual(['Panel principal', 'Mesa de ayuda', 'Sedes', 'Mi cuenta', 'Avisos'])
  })

  it('never shows disabled future modules', () => {
    const shown = labels(visibleNav(NAV, ALL))
    expect(shown).not.toContain('Contabilidad')
    expect(shown).not.toContain('Cotizaciones')
    expect(shown).toEqual(['Panel principal', 'Terceros', 'Mesa de ayuda', 'Usuarios y roles', 'Bitácora', 'Sedes', 'Mi cuenta', 'Avisos'])
  })

  it('declares the spec groups with future modules disabled', () => {
    expect(NAV.map((g) => g.label)).toEqual(['', 'Comercial', 'Servicio', 'Operación', 'Finanzas', 'Gestión TIC', 'Configuración', 'Cuenta'])
    const contab = NAV.flatMap((g) => g.items).find((i) => i.label === 'Contabilidad')
    expect(contab?.enabled).toBe(false)
  })

  it('shows "Usuarios y roles" to roles-only users, pointing at /roles', () => {
    const item = visibleNav(NAV, ['sistema.roles.ver']).flatMap((g) => g.items).find((i) => i.label === 'Usuarios y roles')
    expect(item?.path).toBe('/roles')
    const full = visibleNav(NAV, ['sistema.usuarios.ver', 'sistema.roles.ver']).flatMap((g) => g.items).find((i) => i.label === 'Usuarios y roles')
    expect(full?.path).toBe('/usuarios')
    expect(labels(visibleNav(NAV, ['core.sedes.ver']))).not.toContain('Usuarios y roles')
  })

  it('shows "Catálogo e inventario" with operacion.catalogo.ver', () => {
    const item = visibleNav(NAV, ['operacion.catalogo.ver']).flatMap((g) => g.items).find((i) => i.label === 'Catálogo e inventario')
    expect(item?.path).toBe('/catalogo')
    expect(labels(visibleNav(NAV, ['core.sedes.ver']))).not.toContain('Catálogo e inventario')
  })

  it('does not mutate the input', () => {
    const before = JSON.stringify(NAV)
    visibleNav(NAV, [])
    expect(JSON.stringify(NAV)).toBe(before)
  })
  it('points "Catálogo e inventario" at /inventario for users with only operacion.inventario.ver', () => {
    const item = visibleNav(NAV, ['operacion.inventario.ver']).flatMap((g) => g.items).find((i) => i.label === 'Catálogo e inventario')
    expect(item?.path).toBe('/inventario')
    expect(isActive(item!, '/inventario/kardex')).toBe(true)
  })
  it('enables "Integraciones" and no longer lists "Integraciones · Shopify"', () => {
    const items = NAV.flatMap((g) => g.items)
    expect(items.find((i) => i.label === 'Integraciones · Shopify')).toBeUndefined()
    const item = visibleNav(NAV, ['sistema.integraciones.ver']).flatMap((g) => g.items).find((i) => i.label === 'Integraciones')
    expect(item?.path).toBe('/integraciones')
  })

  it('shows "Bodegas" under Configuración with core.bodegas.ver', () => {
    const group = visibleNav(NAV, ['core.bodegas.ver']).find((g) => g.label === 'Configuración')
    expect(group?.items.map((i) => i.label)).toContain('Bodegas')
  })
})

describe('v0.4.0 modules (SIGEBOS layout, option A)', () => {
  it('declares them disabled so they never show yet', () => {
    const future = ['Panel gerencial', 'Atención al cliente', 'Comunicaciones', 'Inventario tecnológico', 'Cronograma TIC', 'Servidores TIC']
    const items = NAV.flatMap((g) => g.items)
    for (const label of future) expect(items.find((i) => i.label === label)?.enabled, label).toBe(false)
    expect(labels(visibleNav(NAV, ALL))).not.toContain('Atención al cliente')
  })

  it('Mesa de ayuda enabled for everyone', () => {
    const item = NAV.flatMap((g) => g.items).find((i) => i.label === 'Mesa de ayuda')
    expect(item).toMatchObject({ enabled: true, permission: null, module: 'mesa', path: '/mesa-de-ayuda' })
    expect(labels(visibleNav(NAV, []))).toContain('Mesa de ayuda')
  })

  it('hides disabled modules', () => {
    const all = [...ALL, 'operacion.catalogo.ver']
    const shown = labels(visibleNav(NAV, all, new Set(['mesa', 'terceros', 'catalogo'])))
    expect(shown).not.toContain('Mesa de ayuda')
    expect(shown).not.toContain('Terceros')
    expect(shown).not.toContain('Catálogo e inventario')
    expect(shown).toContain('Sedes')
  })

  it('Cuenta group has Mi cuenta and Avisos', () => {
    const group = visibleNav(NAV, []).find((g) => g.label === 'Cuenta')
    expect(group?.items.map((i) => [i.label, i.path])).toEqual([['Mi cuenta', '/cuenta'], ['Avisos', '/avisos']])
  })

  it('Gestión TIC pages follow their permissions', () => {
    const tic = (perms: string[]) => visibleNav(NAV, perms).find((g) => g.label === 'Gestión TIC')?.items.map((i) => i.path) ?? []
    expect(tic(['sistema.respaldos.ver', 'sistema.errores.ver'])).toEqual(['/tic/errores', '/tic/respaldos'])
    expect(tic(['sistema.modulos.editar', 'sistema.configuracion.editar', 'sistema.rendimiento.ver'])).toEqual(['/tic/modulos', '/tic/configuracion', '/tic/rendimiento'])
  })

  it('gives every item an icon', () => {
    for (const item of NAV.flatMap((g) => g.items)) expect(item.icon, item.label).toBeTruthy()
  })
})
