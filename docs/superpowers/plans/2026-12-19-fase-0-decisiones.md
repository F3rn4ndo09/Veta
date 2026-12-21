# Fase 0 — Decisiones tomadas durante la ejecución y pendientes menores

Registro de las decisiones (rulings) que se tomaron al ejecutar
`2026-12-19-fase-0-plataforma.md` sin consultar, cada una con su costo si
resulta equivocada, y de los hallazgos menores que se dejaron para después.
Rama: `claude/relaxed-galileo-v8h5w3`. Revisar y corregir lo que no
corresponda.

## Decisiones

| # | Decisión | Costo si es equivocada |
|---|---|---|
| R1 | La CI de la tarea 1 solo tiene el job de Go; el job web se agrega en la tarea 10 (antes no existe `web/`). | Edición trivial de CI. |
| R2 | `audit.Handler` se expone en la tarea 3 y se monta tras `rbac.Require("sistema.auditoria.ver")` en la tarea 7. | Ninguno. |
| R3 | Las pruebas de la tarea 7 usaron UUID aleatorios como sede; la tarea 8 agregó la FK y cambió las pruebas a BAQ/BOG sembradas. | Ninguno (aplicado). |
| R4 | El cableado de rutas vive en `cmd/veta/serve.go` (`buildMux`). | Refactor pequeño. |
| R5 | `TrustedProxies` se valida en config; `ClientIP` solo devuelve IPs válidas (llevado a la tarea 3). | Alcance extra pequeño. |
| R6 | Se aceptó que algunos commits de subagentes lleven en el trailer el nombre de su propio modelo. | Cosmético. |
| R7 | `veta migrate down` retrocede un paso; `reset` (a 0) es solo interno, para no borrar producción. | Ninguno. |
| R8 | El tipo de fila de auditoría se llama `audit.Event`. | Solo nombre. |
| R9 | Un salto inválido en `X-Forwarded-For` hace que `ClientIP` devuelva la IP del par. | Ninguno. |
| R10 | Las funciones de contraseña viven en `internal/platform/password` (evita ciclo users↔auth). | Solo nombres. |
| R11 | Firmas de auth: `Authenticator{Login,Logout}`, `Middleware(sessions, userGetter, trusted)`, `Handler.Register/Middleware`. | Ninguno. |
| R12 | Asimetría de bloqueo con correos inexistentes (enumeración débil) aceptada; el límite por IP se agregó en la ola final (R33). | Señal débil de enumeración (401 vs 429). |
| R13 | `Can(nil)` = tiene el permiso por cualquier asignación; `Can(&sede)` = asignación global o de esa sede. | Semántica. |
| R14 | `/auth/me` agrega `all_sedes`. | Ninguno. |
| R15 | `POST /users/{id}/roles` reemplaza el conjunto completo de asignaciones. | Semántica. |
| R16 | Anti-escalamiento: solo `admin_sistema` otorga, quita o acota `admin_sistema`, y solo él edita o reinicia el 2FA de un administrador; quien no es admin solo asigna roles cuyos permisos ya tiene, no cambia sus propios roles y no edita roles que tiene ni les agrega permisos que no tiene (403 `insufficient_privilege`). | Más trabajo manual para administradores. |
| R17 | PATCH de usuario exige `editar` para datos de perfil y `desactivar` para `active`. | Ninguno. |
| R18 | Etiqueta de actor CLI (`user_agent`/`request_id` = `cli`, sin usuario); se endureció en la ola final; la columna `actor_kind` queda para la fase 1. | Distinción débil hasta la fase 1. |
| R19 | Asignar, quitar o re-acotar un rol exige tener cada permiso del rol con cobertura de esa sede (global exige asignación global). | Gerentes de sede no crean asignaciones globales. |
| R20 | Quien no es admin solo edita, desactiva, reinicia 2FA o cambia roles de alguien cuyos permisos (por sede) están cubiertos por los suyos. | Delegación más estricta. |
| R21 | Agregar un permiso a un rol exige tenerlo por asignación global. | Gerentes de sede no amplían roles. |
| R22 | Desactivar una sede anula las asignaciones limitadas a esa sede; no se asignan roles en sedes inactivas. | Reactivar la sede restaura en silencio las asignaciones antiguas. |
| R23 | Regla estricta de número de documento: etiqueta solo si coincide con el tipo (NIT↔31, CC↔13, CE↔22, TI↔12, RC↔11, PEP↔47, PPT↔48), solo dígitos y separadores, sin ceros a la izquierda; alfanuméricos `^[A-Z0-9]{1,20}$`. | Algunos formatos heredados se rechazarán al importar. |
| R24 | `GET /api/v1/permissions` (catálogo) tras `sistema.roles.ver`, para la pantalla de roles. | Ninguno. |
| R25 | Sin atributos `style=` en línea (CSP `style-src 'self'`). | Ninguno. |
| R26 | La SPA distingue 401 `invalid_code`/`invalid_credentials` (se queda en el formulario) de otros 401 (va a `/login`); el DV de terceros se envía aparte. | Ninguno. |
| R27 | La imagen de base de datos usa Ubuntu 26.04 (PostgreSQL 18.7 + pgBackRest 2.58 del archivo de Ubuntu) porque el repositorio PGDG estaba bloqueado en el entorno de construcción. | pgBackRest de *universe* (comunidad) en vez de PGDG; se puede volver a `postgres:18` + PGDG. |
| R28 | El ERP se accede por LAN y Tailscale: Caddy en `VETA_BIND_IP_LAN` y `VETA_BIND_IP_TS`, firewall solo desde `192.168.40.0/24` y `100.64.0.0/10`, un nombre con DNS dividido, CA interna de Caddy instalada en los equipos. | Paso de distribución del certificado raíz. |
| R29 | VM de 4 vCPU, 8 GB, 80 GB delgado en `zfs01.sp` (aviso por el 74 % de ocupación); vzdump solo a `pbs03`, `pbs01` sincroniza; cifrado del lado cliente con custodia de la clave. | Ajustar tamaño si el pool cambia. |
| R30 | Los respaldos de Veta van en su propio namespace `veta` en pbs03 (entrada de almacenamiento dedicada); prune y sync acotados a ese namespace. | Una entrada de almacenamiento más. |
| R31 | Alertas: `OnFailure=` → `alert.sh` (diario del sistema + webhook opcional), chequeo diario de antigüedad del último respaldo y del archivado WAL, y prueba de notificaciones de PVE/PBS. | Configurar un destino de webhook. |
| R32 | Los ajustes de proxy/CA del entorno de construcción salieron de los Dockerfile de producción y quedaron solo en la prueba local. | Ninguno. |
| R33 | La ola de corrección final incluyó: bloqueo real del 2FA, gestión de contraseñas, salir en pantallas de 2FA, validación de `X-Request-ID`, límite por IP, cabeceras `nosniff`/`no-store`, topes de offset, documentación de despliegue y red interna para `veta`. | Ola más grande. |
| R34 | No se reescribió historia publicada (el commit `fb627fa` conserva el título "wip"); consolidar helpers HTTP, rol dueño de `audit_log`, columna `actor_kind` y 2FA por permiso quedan para la fase 1. | Deuda técnica menor. |

## Pendientes menores

### Antes de cargar datos reales (puerta de salida a producción)
- Ejecutar `veta-alert@prueba` y las notificaciones de prueba de PVE/PBS en los servidores reales, y dejar constancia.
- Confirmar con `--help` en el servidor los comandos del runbook marcados "(verificar)", incluido `qmrestore --allow-identity-mismatch` y la sintaxis de matchers de PBS.
- Probar el DNS dividido (opción dnsmasq del runbook, no probada) y `upgrade.sh` de punta a punta en el servidor real.

### Seguridad y autorización (fase 1)
- Permiso dedicado para restablecer contraseña/2FA de terceros: hoy quien tiene `sistema.usuarios.editar` puede hacerlo a pares cubiertos y suplantarlos.
- Columna `actor_kind` en auditoría y rol de base de datos distinto como dueño de `audit_log`.
- 2FA ligado a roles, no a permisos: un permiso `sistema.*` puede darse a un rol sin 2FA.
- Chequeo de reset-mfa sobre objetivo admin en transacción separada (TOCTOU estrecho); roles del llamador sin bloqueo durante los chequeos.
- Quien edita roles puede quitar permisos a roles que no tiene (palanca de negación de servicio, sin escalamiento).
- Las rutas con `Require` (scope nulo) muestran listas globales (usuarios, bitácora) a roles acotados a una sede; los módulos de la fase 1 deben usar `Can(&sede)` para datos de una sede.
- Limitador por IP: desalojo arbitrario al llegar a 10 000 IP (agrupar IPv6 por /64 antes de la fase 1b); una sede detrás de SNAT comparte un solo cupo (subir `VETA_LOGIN_RATE_*`).
- Limpieza periódica de sesiones expiradas (datos personales bajo la Ley 1581) — con el worker de la fase 1.
- Auditoría de intentos con correo inexistente guarda el texto ingresado (podría ser una contraseña).
- Huecos de redacción en auditoría (tipos `Marshaler`, `omitempty`, ciclos, nil tipado).
- `serve` omite en silencio las rutas MFA si la clave de cifrado es inválida: registrar o fallar al arrancar.
- La CSRF global rechaza POST sin `Origin`: los webhooks de Wompi (fase 1b, `veta-public`) necesitan una exención diseñada.

### Robustez y rendimiento
- Argon2 dentro de la transacción ocupa una conexión del pool; el login no revoca la cookie de sesión previa; condición de carrera Lookup/Revoke; error de revocación tragado en el middleware.
- `ClientIP` con par no parseable (IPv6 con zona, socket unix); cabecera XFF multilínea.
- `ListUsers` no escapa comodines ILIKE en `q`.
- Búsqueda de terceros: la forma con OR no usa los índices con plan genérico (aceptable con pocos miles de filas).
- `Update` de terceros re-valida el número guardado: filas heredadas no conformes bloquean un PATCH no relacionado (relevante para la importación desde Siigo).
- Rutas `/api` con método no permitido responden 404 en vez de 405.

### Despliegue
- El rollback de `upgrade.sh` usa el `docker-compose.yml` del checkout nuevo (el runbook indica volver al checkout anterior).
- Margen de espacio de `restore-test.sh` debería incluir `max_wal_size`.
- La prueba local deja imágenes `veta-smoke-base-*`.
- `pvesm add … --password` queda visible un instante en la lista de procesos.
- El cambio de redes de compose rompería una actualización en sitio desde el diseño anterior (nada desplegado aún).

### Calidad, pruebas y UX
- Pruebas faltantes: tope y valor por defecto de `limit` en auditoría, ramas 401/500 del gate de 2FA, creación concurrente de sedes con código duplicado; la prueba de montaje de la SPA acepta 200 o 503.
- Mensaje "solo admite dígitos" también para pasaportes; `ToUpper` antes del chequeo ASCII acepta `ı`/`ſ`.
- El `+` de teléfonos recibe apóstrofo en el CSV; `DisplayName` no colapsa espacios internos.
- NIT con DV pegado sin guion es ambiguo (la UI envía el DV aparte).
- Tabla de roles sin paginar; nombres de actores en la bitácora vía `/users?limit=200` con errores tragados; `/.gitkeep` servido y `favicon` cae en `index.html`; avatar sin `role="img"`.
- Errores y helpers HTTP (`decode`, `writeJSON`, `pathID`) duplicados en 5 paquetes; códigos de error no uniformes.
- Actualizaciones indirectas de dependencias sin relación en `go.mod`; decodificación base64 antes del tope de longitud.
- `dummyHash` calculado en init; `Sessions.Create` repite `InTx`; agrupación de imports en `totp.go`.
- Tarea 1: cinco menores de estilo y de configuración (#4–8 de su revisión) sin detalle conservado.
