// Package rbac holds the permission catalog, role administration and the
// authorizer. Permissions are always read from the database, never cached.
package rbac

import (
	"sort"

	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

// Permission is a catalog key such as "core.terceros.ver".
type Permission string

// PermissionDef describes one catalog entry.
type PermissionDef struct {
	Key, Module, Label string
}

// Phase 0 permission keys. Later phases append to All.
const (
	UsuariosVer        Permission = "sistema.usuarios.ver"
	UsuariosCrear      Permission = "sistema.usuarios.crear"
	UsuariosEditar     Permission = "sistema.usuarios.editar"
	UsuariosDesactivar Permission = "sistema.usuarios.desactivar"
	RolesVer           Permission = "sistema.roles.ver"
	RolesEditar        Permission = "sistema.roles.editar"
	AuditoriaVer       Permission = "sistema.auditoria.ver"
	SedesVer           Permission = "core.sedes.ver"
	SedesCrear         Permission = "core.sedes.crear"
	SedesEditar        Permission = "core.sedes.editar"
	TercerosVer        Permission = "core.terceros.ver"
	TercerosCrear      Permission = "core.terceros.crear"
	TercerosEditar     Permission = "core.terceros.editar"
	TercerosExportar   Permission = "core.terceros.exportar"

	// Phase 1.
	CatalogoVer         Permission = "operacion.catalogo.ver"
	CatalogoCrear       Permission = "operacion.catalogo.crear"
	CatalogoEditar      Permission = "operacion.catalogo.editar"
	CatalogoPrecios     Permission = "operacion.catalogo.precios"
	CatalogoPublicar    Permission = "operacion.catalogo.publicar"
	CatalogoCostos      Permission = "operacion.catalogo.costos"
	InventarioVer       Permission = "operacion.inventario.ver"
	InventarioAjustar   Permission = "operacion.inventario.ajustar"
	InventarioAprobar   Permission = "operacion.inventario.aprobar"
	InventarioTrasladar Permission = "operacion.inventario.trasladar"
	BodegasVer          Permission = "core.bodegas.ver"
	BodegasEditar       Permission = "core.bodegas.editar"
	IntegracionesVer    Permission = "sistema.integraciones.ver"
	IntegracionesEditar Permission = "sistema.integraciones.editar"

	// v0.4.0.
	MesaAtender         Permission = "servicio.mesa.atender"
	MesaConfigurar      Permission = "servicio.mesa.configurar"
	ModulosEditar       Permission = "sistema.modulos.editar"
	ConfiguracionEditar Permission = "sistema.configuracion.editar"
	ErroresVer          Permission = "sistema.errores.ver"
	RendimientoVer      Permission = "sistema.rendimiento.ver"
	RespaldosVer        Permission = "sistema.respaldos.ver"
)

// AdminRoleKey is the role that holds every catalog permission and cannot be
// edited through the API.
const AdminRoleKey = "admin_sistema"

// ErrLastAdmin is returned when a change would leave no active administrator.
var ErrLastAdmin = users.ErrLastAdmin

// All is the permission catalog.
var All = []PermissionDef{
	{string(UsuariosVer), "Sistema", "Ver usuarios"},
	{string(UsuariosCrear), "Sistema", "Crear usuarios"},
	{string(UsuariosEditar), "Sistema", "Editar usuarios y sus roles"},
	{string(UsuariosDesactivar), "Sistema", "Activar y desactivar usuarios"},
	{string(RolesVer), "Sistema", "Ver roles"},
	{string(RolesEditar), "Sistema", "Editar permisos de roles"},
	{string(AuditoriaVer), "Sistema", "Ver auditoría"},
	{string(SedesVer), "Núcleo", "Ver sedes"},
	{string(SedesCrear), "Núcleo", "Crear sedes"},
	{string(SedesEditar), "Núcleo", "Editar sedes"},
	{string(TercerosVer), "Núcleo", "Ver terceros"},
	{string(TercerosCrear), "Núcleo", "Crear terceros"},
	{string(TercerosEditar), "Núcleo", "Editar terceros"},
	{string(TercerosExportar), "Núcleo", "Exportar terceros"},
	{string(BodegasVer), "Núcleo", "Ver bodegas"},
	{string(BodegasEditar), "Núcleo", "Crear y editar bodegas"},
	{string(CatalogoVer), "Catálogo", "Ver catálogo"},
	{string(CatalogoCrear), "Catálogo", "Crear productos y categorías"},
	{string(CatalogoEditar), "Catálogo", "Editar productos, variantes e imágenes"},
	{string(CatalogoPrecios), "Catálogo", "Cambiar precios"},
	{string(CatalogoPublicar), "Catálogo", "Publicar y despublicar en la web"},
	{string(CatalogoCostos), "Catálogo", "Ver costos"},
	{string(InventarioVer), "Inventario", "Ver existencias y kardex"},
	{string(InventarioAjustar), "Inventario", "Crear ajustes y saldos iniciales"},
	{string(InventarioAprobar), "Inventario", "Aprobar o rechazar ajustes"},
	{string(InventarioTrasladar), "Inventario", "Despachar y recibir traslados"},
	{string(IntegracionesVer), "Sistema", "Ver integraciones"},
	{string(IntegracionesEditar), "Sistema", "Emitir y revocar tokens"},
	{string(MesaAtender), "Mesa de ayuda", "Atender tickets (ver todos, asignar, cambiar estado, notas internas)"},
	{string(MesaConfigurar), "Mesa de ayuda", "Configurar categorías y tiempos de respuesta"},
	{string(ModulosEditar), "Sistema", "Activar y desactivar módulos"},
	{string(ConfiguracionEditar), "Sistema", "Editar la configuración general"},
	{string(ErroresVer), "Sistema", "Ver y resolver errores del sistema"},
	{string(RendimientoVer), "Sistema", "Ver rendimiento"},
	{string(RespaldosVer), "Sistema", "Ver el estado de los respaldos"},
}

// Valid reports whether key is in the catalog.
func Valid(key string) bool {
	for _, d := range All {
		if d.Key == key {
			return true
		}
	}
	return false
}

func allKeys() []string {
	out := make([]string, len(All))
	for i, d := range All {
		out[i] = d.Key
	}
	sort.Strings(out)
	return out
}
