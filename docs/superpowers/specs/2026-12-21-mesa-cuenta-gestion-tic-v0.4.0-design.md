# Veta v0.4.0: Mesa de ayuda, Cuenta y Gestión TIC

Fecha: 2026-12-21 · Estado: aprobado («Me parece bien, continúa con todo eso»)

## 1. Intención y porqué

Es el bloque 1 de los módulos tomados de SIGEBOS (opción A: adaptados a una empresa privada). El orden acordado es:

1. Mesa de ayuda, Cuenta y Gestión TIC (este documento).
2. Inventario tecnológico y Cronograma TIC.
3. Servidores TIC y Panel gerencial.
4. Atención al cliente (PQR) y Comunicaciones.

Supellex no tiene hoy un canal ordenado para que los empleados de las sedes reporten fallas de tecnología. Llegan por WhatsApp y se pierden. El administrador (área TIC) necesita:

- **Mesa de ayuda:** una cola con códigos, prioridades, tiempos de respuesta (ANS) e historial.
- **Cuenta:** que cada persona gestione lo suyo (perfil, contraseña, segundo factor, sesiones, sus datos) sin pedírselo a TIC.
- **Gestión TIC:** administrar y vigilar la plataforma desde la propia aplicación. Esto cubre módulos, configuración, errores, rendimiento y estado de los respaldos, más lo que ya existe (usuarios, roles, auditoría e integraciones).

## 2. Metas, no-metas y anti-metas

**Metas**

- **Tickets.** Cualquier empleado crea un ticket. TIC lo atiende con estados, ANS por prioridad y comentarios públicos e internos. Cada ticket lleva historial de eventos y adjuntos (capturas de pantalla). Todo cambio queda en la auditoría.
- **Avisos en el portal.** Una campana en la cabecera con contador y marcar como leído. Avisa de tickets nuevos, asignaciones, comentarios, cambios de estado y vencimientos.
- **Cuenta** (`/cuenta`), con estas partes:
  - perfil (nombre, celular, cargo);
  - cambiar la contraseña;
  - activar y desactivar el segundo factor (TOTP con código QR);
  - sesiones abiertas, con la opción de cerrar una o todas las demás;
  - descargar mis datos (Ley 1581, hábeas data);
  - preferencia de tema.
- **Gestión TIC**, con estas páginas:
  - Módulos (activar o desactivar los módulos de negocio);
  - Configuración (datos de la empresa, horario laboral, ANS y categorías de la mesa);
  - Errores del sistema (agrupados, de servidor y de navegador, con opción de marcarlos como resueltos);
  - Rendimiento (tiempos por ruta y peticiones lentas);
  - Respaldos (solo consulta).

**No-metas**

- Correo, WhatsApp o notificaciones push: Veta no tiene SMTP. Los avisos se ven solo dentro del portal.
- Días festivos en el cálculo de ANS: solo se usa el horario laboral semanal.
- Lanzar, restaurar o borrar respaldos desde la web.
- Accesos por usuario a módulos: los roles ya cubren eso.
- Las Core Web Vitals del navegador, que SIGEBOS sí mide; aquí se miden solo tiempos de servidor.
- Adjuntos que no sean imagen. El almacén de archivos actual acepta JPEG, PNG y WebP. Los PDF quedan para después.
- Base de conocimiento o respuestas predefinidas.

**Anti-metas**

- **Que un empleado vea tickets ajenos o notas internas.** Las notas internas nunca salen en la API para quien no atiende.
- **Que la telemetría (errores y rendimiento) frene o tumbe peticiones.** Se registra en segundo plano y con límites. Si falla, se pierde la medida, nunca la petición.
- **Que desactivar un módulo bloquee a TIC fuera de Gestión TIC o de la Cuenta.** Esos dos no se pueden desactivar.
- **Guardar secretos o datos de otros en la descarga de datos personales.** Se excluyen los hashes, el secreto TOTP y los tokens.

## 3. Restricciones

- **Stack actual:**
  - Go 1.27 monolito con `net/http` ServeMux;
  - pgx v5 + sqlc y migraciones goose (siguiente: `00015`);
  - React 19 + react-router + Tailwind 4 y los tokens de la v0.3.0.
- **CSP estricta** (`style-src 'self'`): sin atributos `style`. El QR del TOTP se dibuja como SVG generado en el servidor o como `data:` PNG (la CSP permite `img-src data:`).
- **Patrones existentes:**
  - `guard(perm)` para cada ruta; `guard("")` cuando el handler decide los permisos.
  - `audit.Record` dentro de la misma transacción.
  - `httpx.WriteError(code, msg)` en español.
  - Páginas con `PageHeader`, `Card`, `Skeleton` y `Button busy`.
- **Despliegue:**
  - `upgrade.sh` en la VM 100 con pgBackRest previo y rollback.
  - La app no ve pgBackRest, que corre en el contenedor `db`.
- **Sin secretos en el repositorio.**

## 4. Enfoques considerados

| Enfoque | Qué implica | Contras |
|---|---|---|
| **A. Un paquete por dominio dentro del monolito** (elegido) | `internal/helpdesk`, `internal/platform/notify`, `internal/platform/settings`, `internal/platform/modules`, `internal/platform/telemetry`, `internal/platform/backups` y la cuenta en `internal/platform/account`. Siguen el patrón de `sedes` y `catalog`. | Más paquetes, pero cada uno es pequeño y probado. |
| B. Todo en un paquete `tic` | Menos cableado. | Mezcla dominios. Notificaciones y configuración los usarán otros módulos (PQR, cronograma). |
| C. Mesa de ayuda con una herramienta externa (Zammad, GLPI) | Funciones maduras. | Otro servicio que operar y respaldar. Doble usuario. Va contra el «todo en Veta» del proyecto. |

El usuario delegó el cómo («toma las mejores decisiones»).

## 5. Diseño

### 5.1 Permisos nuevos (catálogo `rbac.All`)

| Clave | Módulo | Etiqueta |
|---|---|---|
| `servicio.mesa.atender` | Mesa de ayuda | Atender tickets (ver todos, asignar, cambiar estado, notas internas) |
| `servicio.mesa.configurar` | Mesa de ayuda | Configurar categorías y ANS |
| `sistema.modulos.editar` | Sistema | Activar y desactivar módulos |
| `sistema.configuracion.editar` | Sistema | Editar la configuración general |
| `sistema.errores.ver` | Sistema | Ver y resolver errores del sistema |
| `sistema.rendimiento.ver` | Sistema | Ver rendimiento |
| `sistema.respaldos.ver` | Sistema | Ver el estado de los respaldos |

- Crear tickets y ver los propios no necesita permiso: basta con haber iniciado sesión. En el menú, «Mesa de ayuda» tiene `permission: null`.
- `admin_sistema` recibe todo, como siempre.
- La migración da `servicio.mesa.atender` a nadie más. A `gerencia` le da `sistema.errores.ver`, `sistema.rendimiento.ver` y `sistema.respaldos.ver`, todos de solo lectura.

### 5.2 Mesa de ayuda (`internal/helpdesk`)

**Tablas** (migración `00015_helpdesk.sql`):

- **`helpdesk_categories`**
  - `id uuid`;
  - `name text` único entre las activas;
  - `active bool`;
  - `sort int`;
  - `owner_role_id uuid NULL` (rol responsable, para crecer luego a temas no TIC; hoy es solo informativo).
  - Semilla: Equipos de cómputo, Impresoras y escáneres, Red e internet, Correo y cuentas, Veta (este sistema), Telefonía y celulares, Software y licencias, Otro.
- **`helpdesk_sla`**
  - `priority text PK` (`baja|media|alta|critica`);
  - `response_minutes int`;
  - `resolution_minutes int`;
  - `always bool` (true = 24/7, false = horario laboral).
  - Semilla:

    | Prioridad | Respuesta | Solución | Horario |
    |---|---|---|---|
    | baja | 8 h | 72 h | laboral |
    | media | 4 h | 24 h | laboral |
    | alta | 1 h | 8 h | laboral |
    | crítica | 30 min | 4 h | 24/7 |
- **`helpdesk_counters`**: `year int PK`, `last int`. El consecutivo se toma con `UPDATE … RETURNING` dentro de la transacción.
- **`helpdesk_tickets`**
  - `id`;
  - `code text unique` (`TIC-2026-0001`, consecutivo de 4 cifras con relleno);
  - `requester_id`, `created_by`, `assignee_id NULL`, `category_id`, `sede_id NULL`;
  - `asset text` (equipo afectado, texto libre hasta que exista el Inventario tecnológico);
  - `title` (≤150), `description` (≤5000);
  - `priority`, `status`;
  - `first_response_at`, `resolved_at`, `closed_at`, `canceled_at`;
  - `response_due_at`, `resolution_due_at`;
  - `paused_since NULL`, `paused_seconds int`;
  - `overdue_notified_at NULL`;
  - `solution text`, `cancel_reason text`;
  - `reopen_count int`;
  - `created_at`, `updated_at`.
  - Índices: `(status)`, `(assignee_id)`, `(requester_id)`, `(resolution_due_at)`.
- **`helpdesk_comments`**: `id`, `ticket_id`, `author_id`, `body` (≤5000), `internal bool`, `created_at`.
- **`helpdesk_attachments`**: `ticket_id`, `comment_id NULL`, `file_sha256` (FK `files`), `uploaded_by`, `created_at`.
- **`helpdesk_events`**: `id`, `ticket_id`, `actor_id NULL`, `kind` (`created|assigned|status|priority|category|comment|reopened|overdue`), `from_value`, `to_value`, `note`, `created_at`.

**Estados y transiciones**

```
abierto ──► en_proceso ──► resuelto ──► cerrado
   │            │  ▲           │
   │            ▼  │           └─► en_proceso (reapertura, solo el solicitante, ≤7 días)
   │         en_espera
   └────────────┴──► cancelado (con motivo)
```

- **Quién mueve el ticket:**
  - Solo quien atiende pasa a `en_proceso`, `en_espera` y `resuelto`; `resuelto` exige el texto de `solution`.
  - El solicitante puede **cancelar** su ticket si sigue `abierto`. Quien atiende puede cancelar en cualquier estado no final.
  - El solicitante **cierra** (confirma) un ticket resuelto o lo **reabre** dentro de 7 días (`reopen_count++`, evento `reopened`).
  - Un ticket `resuelto` sin acción del solicitante se cierra solo a los 7 días, por el trabajador de fondo (§5.4).
- **Primera respuesta:** el primer comentario público o el primer cambio de estado hecho por alguien distinto del solicitante fija `first_response_at`.
- **Prioridad:** la elige el solicitante al crear (por defecto `media`). Quien atiende puede cambiarla; al cambiarla se recalculan los vencimientos desde `created_at`.

**Cálculo del ANS** (función pura `sla.Due(start, minutes, always, schedule)` con pruebas de tabla):

- Con `always`, el vencimiento es `start + minutes`.
- Sin `always`, se suman minutos solo dentro del horario laboral de la configuración.
  - Por defecto: lunes a viernes 08:00–18:00 y sábado 09:00–13:00, en zona `America/Bogota`.
  - El horario se lee al crear el ticket y al cambiar la prioridad.
- La pausa `en_espera` acumula `paused_seconds`. Al salir de espera, los vencimientos pendientes se corren en ese tiempo, contado en reloj calendario (decisión simple: se corre lo esperado, no las horas laborales).
- `vencido` es derivado, no un estado: `status ∈ {abierto, en_proceso}` y `now > resolution_due_at` (o `> response_due_at` sin `first_response_at`).

**Visibilidad**

- Sin `servicio.mesa.atender`, el usuario ve solo los tickets donde es `requester_id`. Nunca ve comentarios `internal` ni eventos de notas internas.
- Quien atiende ve todos. Se puede filtrar por estado, prioridad, categoría, sede, asignado (`yo`, `sin asignar`, usuario), vencidos y texto (código o título).

**API** (`/api/v1/helpdesk/...`; todas pasan por `guard("")` y el handler decide):

| Ruta | Para qué |
|---|---|
| `GET /tickets?scope=mine|all&status=&priority=&category=&sede=&assignee=&overdue=&q=&limit=&offset=` | Listar |
| `POST /tickets` | Crear: categoría, prioridad, sede, equipo, título, descripción, `attachments: [sha256]` |
| `GET /tickets/{code}` | El ticket con sus comentarios, adjuntos y eventos, filtrados por visibilidad |
| `POST /tickets/{code}/comments` | `{body, internal, attachments}`; `internal` exige atender |
| `POST /tickets/{code}/assign` | `{assignee_id|null}`; el asignado debe tener `servicio.mesa.atender` |
| `POST /tickets/{code}/status` | `{status, solution?, reason?}`, validado contra la tabla de transiciones y el rol |
| `PATCH /tickets/{code}` | `{priority?, category_id?}`, solo quien atiende |
| `GET /summary` | Contadores para el encabezado de la bandeja: abiertos, sin asignar, vencidos, míos |
| `GET /categories`, `GET /sla` | Lectura para cualquier usuario con sesión |
| `POST/PATCH /categories`, `PUT /sla/{priority}` | `servicio.mesa.configurar` |

- **Adjuntos:** se suben antes con `POST /api/v1/files`, como hoy, que exige un permiso. Ruling: se añade `POST /api/v1/helpdesk/uploads`, que solo pide sesión y reutiliza `files.Store.Put` (imágenes de hasta 10 MiB, máximo 5 por mensaje).
- **Lectura de un adjunto:** la ruta actual de archivos pide un permiso del catálogo. Se sirve por `GET /api/v1/helpdesk/tickets/{code}/attachments/{sha}`, que comprueba que el usuario puede ver el ticket.

**Pantallas** (`web/src/pages/helpdesk/`):

- **`/mesa-de-ayuda`**
  - Pestañas «Mis tickets» y «Bandeja», esta solo para quien atiende.
  - Encabezado con 4 cifras (abiertos, sin asignar, vencidos, míos) para quien atiende.
  - Tabla con código, título, prioridad (badge), estado (badge), ANS (restante o «vencido» en rojo), asignado y fecha.
  - Botón «Nuevo ticket».
- **`/mesa-de-ayuda/nuevo`:** formulario (categoría, prioridad con su ANS explicado, sede preseleccionada del selector de sede, equipo, título, descripción, capturas).
- **`/mesa-de-ayuda/:code`**
  - Columna principal: descripción y conversación con comentarios y eventos intercalados en el tiempo. Las notas internas llevan fondo distinto y la etiqueta «Interna».
  - Columna lateral: estado, prioridad, categoría, asignado, sede, equipo y vencimientos.
  - Acciones según rol y estado.
- **Configuración** de categorías y ANS en Gestión TIC → Configuración, pestaña «Mesa de ayuda».

### 5.3 Avisos (`internal/platform/notify`)

- **Tabla `notifications`:** `id`, `user_id`, `kind`, `title` (≤150), `body` (≤300), `link` (ruta interna que empieza con `/`), `read_at NULL`, `created_at`. Índice `(user_id, read_at, created_at desc)`.
- **`notify.Send(ctx, tx, userIDs []uuid.UUID, n Notice)`:** se usa dentro de la transacción del cambio. Deduplica destinatarios y nunca avisa al actor de su propia acción.
- **API:**
  - `GET /api/v1/notifications?unread=&limit=` → `{items, unread}`;
  - `POST /api/v1/notifications/{id}/read`;
  - `POST /api/v1/notifications/read-all`.
- **Limpieza:** el trabajador de fondo borra las notificaciones leídas de más de 90 días.
- **Web:**
  - Campana en la cabecera, entre la búsqueda y la cuenta: contador, `glass-3 pop` con las últimas 10, «Marcar todas como leídas» y «Ver todas» (`/avisos`).
  - Consulta el contador cada 60 s y al volver a la pestaña (`visibilitychange`). No usa WebSocket.
- **Eventos de la mesa:**

  | Evento | A quién |
  |---|---|
  | Ticket creado | A quienes atienden |
  | Asignado | Al asignado |
  | Comentario público | Al solicitante y al asignado; a quienes atienden si no hay asignado |
  | Cambio de estado | Al solicitante |
  | Vencido | Al asignado, o a quienes atienden si no hay asignado; una sola vez |
  | Reabierto | Al asignado |

### 5.4 Trabajador de fondo (`cmd/veta/serve.go`)

- Una gorrutina con `time.Ticker` de 1 min y contexto de apagado. Cada ciclo:
  1. marca y avisa los tickets vencidos aún no avisados;
  2. cierra los tickets `resuelto` de hace más de 7 días;
  3. vuelca el búfer de rendimiento (§5.8);
  4. una vez al día, limpia avisos y datos de rendimiento viejos.
- Un fallo se registra con `slog` y en Errores del sistema, y no detiene el ciclo.
- Un solo proceso `veta`: no se necesita candado distribuido. Se deja `pg_try_advisory_lock` por si algún día hay dos réplicas.

### 5.5 Cuenta (`internal/platform/account` + `/cuenta`)

**Migración:** `users` gana `phone text NOT NULL DEFAULT ''` y `job_title text NOT NULL DEFAULT ''`. Usuarios (Gestión TIC) también los edita.

**API** (solo sesión, siempre sobre el propio usuario):

| Ruta | Qué hace |
|---|---|
| `GET /api/v1/account` | Perfil, roles con sede, si el TOTP está activo, si algún rol lo exige y el último ingreso |
| `PATCH /api/v1/account` | `{full_name, phone, job_title}`. El correo no se cambia aquí: lo cambia TIC, porque es el usuario de ingreso |
| `POST /api/v1/auth/password` | Ya existe (cambiar contraseña) |
| `POST /api/v1/auth/mfa/enroll` y `/confirm` | Ya existen. Ruling: `enroll` añade `qr_svg` (SVG generado en el servidor) a la respuesta, para que la web lo pinte como `<img src="data:image/svg+xml;base64,…">` |
| `POST /api/v1/account/mfa/disable` | `{password, code}`. Se rechaza si algún rol del usuario exige 2FA |
| `GET /api/v1/account/sessions` | Sesiones vigentes: dispositivo resumido del user agent, IP, creada, última actividad y cuál es la actual |
| `DELETE /api/v1/account/sessions/{id}` | Cerrar una sesión propia que no sea la actual |
| `POST /api/v1/account/sessions/revoke-others` | Cerrar todas las demás sesiones |
| `GET /api/v1/account/export` | JSON descargable (`Content-Disposition: attachment`): perfil, roles, sesiones, tickets propios con comentarios públicos, avisos y eventos de auditoría donde el usuario es el actor (últimos 12 meses). Sin hashes, secretos ni notas internas. Queda en la auditoría |

Cada cambio queda en la auditoría con las acciones `account.profile`, `account.mfa_disabled`, `account.session_revoked` y `account.export`.

**Pantalla `/cuenta`** (tarjetas en columna, al estilo SIGEBOS «Mi cuenta»):

- Perfil.
- Seguridad: contraseña (reutiliza el formulario de `ChangePasswordPage`), segundo factor (estado; activar con QR, código y confirmación; desactivar) y sesiones.
- Preferencias: tema.
- Mis datos: descargar.

La ruta `/cuenta/contrasena` sigue funcionando para el cambio forzado. En el menú de la cuenta, «Mi cuenta» sustituye a «Cambiar contraseña», y en el grupo «Cuenta» del menú lateral aparece «Mi cuenta».

### 5.6 Módulos (`internal/platform/modules`)

- **Tabla `modules`:** `key text PK`, `enabled bool`, `updated_at`, `updated_by`. Semilla, todas activas: `terceros`, `catalogo` (incluye inventario), `mesa`.
- **Mapa en código:** módulo → prefijos de API y rutas web.

  | Módulo | API | Web |
  |---|---|---|
  | `terceros` | `/api/v1/terceros` | `/terceros` |
  | `catalogo` | `/api/v1/catalog`, `/api/v1/inventory`, `/api/v1/bodegas` | `/catalogo`, `/inventario` |
  | `mesa` | `/api/v1/helpdesk` | `/mesa-de-ayuda` |

  Los módulos futuros se añaden al mapa al construirse.
- **Middleware `modules.Gate`** (antes del mux): si la ruta cae en un módulo desactivado, responde `403 {"code":"module_disabled"}`. El estado se cachea 10 s en memoria y se invalida al cambiar.
- **No se pueden desactivar:** Gestión TIC, Cuenta, Panel principal, Sedes ni la API pública de la tienda, que usa `storefront` (decisión: se protege la web pública; si se desactiva `catalogo`, la API de tienda sigue respondiendo).
- **API:**
  - `GET /api/v1/modules`, con sesión: `{items:[{key,label,enabled}]}`. La web oculta del menú lo desactivado.
  - `PUT /api/v1/modules/{key}` `{enabled}`, con `sistema.modulos.editar` y auditoría.
- **Pantalla:** Gestión TIC → Módulos, con interruptores y descripción. Avisa: «Los usuarios dejarán de ver este módulo; sus datos se conservan».

### 5.7 Configuración (`internal/platform/settings`)

- **Tabla `settings`:** `key text PK`, `value jsonb`, `updated_at`, `updated_by`.
- **Claves tipadas en código,** con valor por defecto y validación:
  - `empresa`: `{razon_social, nit, dv, telefono, correo}`;
  - `horario_laboral`: `{dias: [{dia: 1..7, inicio:"08:00", fin:"18:00"}], zona:"America/Bogota"}`.
- **API:** `GET /api/v1/settings` (sesión, solo lectura de lo no sensible) y `PUT /api/v1/settings/{key}` (`sistema.configuracion.editar`, con auditoría de antes y después).
- **Pantalla:** Gestión TIC → Configuración, con pestañas General, Horario laboral y Mesa de ayuda (categorías y ANS, esta última con `servicio.mesa.configurar`).

### 5.8 Errores y rendimiento (`internal/platform/telemetry`)

**Errores**

- **Tabla `system_errors`:**
  - `fingerprint text PK` (sha256 de fuente + mensaje normalizado + primera línea útil de la pila o ruta);
  - `source` (`server|browser|worker`);
  - `message` (≤500), `detail` (≤4000);
  - `path`;
  - `first_seen`, `last_seen`, `count`;
  - `last_request_id`, `last_user_id NULL`;
  - `resolved_at NULL`, `resolved_by NULL`.
  - `UPSERT` incrementa `count` y, si estaba resuelto y reaparece, quita `resolved_at` (reabre).
- **Qué se captura:**
  - **Servidor:** los pánicos que recupera `accessLog` y las respuestas 5xx. Ruling: `httpx` expone un `ErrorSink` opcional; las 5xx se registran con la ruta y el `request_id`, porque el cuerpo del error no tiene detalle.
  - **Trabajador:** los fallos de cada tarea.
  - **Navegador:** `POST /api/v1/telemetry/client-errors` (sesión; ≤8 KiB; máximo 20 por minuto por usuario en memoria) con `{message, stack, path}`, desde `window.onerror`, `unhandledrejection` y el `errorElement` de react-router.
- **Escritura:** asíncrona, con un canal con búfer de 256. Si se llena, se descarta y se cuenta en el log.
- **API:**
  - `GET /api/v1/telemetry/errors?status=open|resolved&source=`;
  - `POST /api/v1/telemetry/errors/{fingerprint}/resolve` (`sistema.errores.ver`).
- **Pantalla:** tabla agrupada (mensaje, fuente, veces, última vez, ruta), detalle desplegable con la pila y «Marcar resuelto». El menú lleva un contador de abiertos, como en SIGEBOS.

**Rendimiento**

- `accessLog` ya mide cada petición. Se añade un recolector en memoria por `(hora, método, patrón de ruta)` con `count`, `total_ms`, `max_ms`, `errors_5xx` y un histograma por umbrales (≤100, ≤300, ≤1000, >1000 ms).
- **Patrón de ruta:** el `r.Pattern` del ServeMux interno (p. ej. `GET /api/v1/helpdesk/tickets/{code}`). Nunca la URL cruda, para no guardar datos en la ruta. El builder verifica que el patrón llega al middleware exterior; si no, el mux interno lo anota en un portador del contexto.
- **Volcado:** cada minuto se vuelca a **`perf_route_hourly`** (`hour timestamptz`, `method`, `pattern`, `count`, `total_ms`, `max_ms`, `errors`, `b100`, `b300`, `b1000`, `bslow`; PK de las tres primeras).
- **Peticiones lentas** (>1000 ms): se guardan en **`perf_slow_requests`** (`at`, `method`, `pattern`, `ms`, `status`, `request_id`), hasta 500 por día.
- **Retención:** 30 días.
- **API:** `GET /api/v1/telemetry/performance?period=1d|7d|30d` → tabla por ruta (peticiones, promedio, p95 aproximado del histograma, máximo, errores) más las últimas 50 lentas.
- **Pantalla:** el periodo, cuatro cifras (peticiones, promedio, % lentas, errores), la tabla ordenable y la lista de lentas.

### 5.9 Respaldos (solo consulta; `internal/platform/backups`)

- **Tabla `backup_runs`:** `id`, `kind` (`full|diff`), `label`, `status` (`ok|failed`), `started_at`, `finished_at`, `size_bytes NULL`, `repo_size_bytes NULL`, `message` (≤1000), `source` (`timer|upgrade|manual`).
- **Escritura** desde `deploy/scripts/backup.sh` en el host:
  - Al terminar, con éxito o con fallo (`trap`), inserta una fila con `compose exec -T db psql` como el rol dueño.
  - El `INSERT` está protegido: si la tabla no existe (base aún sin migrar), el error se ignora y el respaldo no falla por eso.
  - `upgrade.sh` pasa `VETA_BACKUP_SOURCE=upgrade`.
  - Los valores van como variables `psql -v` y consultas con `:'var'`, sin interpolar en el SQL.
- **API:** `GET /api/v1/backups` (`sistema.respaldos.ver`) → últimos 30 más un resumen:
  - último correcto y su antigüedad;
  - estado: «al día» si hay un completo o diferencial correcto en las últimas 26 h, «atrasado» si no, «sin datos» si no hay ninguno.
- **Pantalla:** Gestión TIC → Respaldos, con el resumen en una tarjeta grande (verde, ámbar o gris), la tabla y una nota que explica la política (pgBackRest local con verificación; copias PBS administradas en Proxmox).
- **Lo que no hace:** desde la web no se lanzan, restauran ni borran respaldos.

### 5.10 Menú y rutas web

- **Grupos:** como en la v0.3.0, más un grupo **«Cuenta»** al final con «Mi cuenta» y «Avisos». Gestión TIC queda así:
  - Usuarios, Roles, Módulos, Configuración, Errores del sistema (con contador), Rendimiento, Respaldos, Auditoría, Integraciones.
- **Navegación interna:** las pestañas de `SystemTabs` se amplían con las páginas nuevas, todas con su permiso.
- **Mesa de ayuda:** pasa a `enabled: true`, con `permission: null`.
- **Módulos desactivados:** el menú los filtra con `GET /api/v1/modules`, que se carga con la sesión.
- **Campana de avisos:** en la cabecera.

### 5.11 Auditoría

Cada acción que cambia algo registra un evento:

- **Tickets:** `helpdesk.ticket.created`, `.assigned`, `.status`, `.updated`, `.comment` (sin el cuerpo de las notas internas en `after`, solo su id).
- **Configuración:** `helpdesk.category.*`, `helpdesk.sla.updated`, `settings.updated`.
- **Plataforma:** `modules.updated`, `telemetry.error_resolved`.
- **Cuenta:** `account.*`.

## 6. Pruebas

- **Go**, con la base de prueba (`VETA_TEST_DATABASE_URL`):
  - transiciones de estado por rol (tabla);
  - visibilidad: un empleado no ve tickets ajenos ni notas internas, ni por la lista, ni por el detalle, ni por los adjuntos;
  - el consecutivo bajo concurrencia;
  - el ANS con el horario laboral (tabla de casos: viernes 17:30 + 1 h → lunes 08:30; sábado; 24/7);
  - pausa y reanudación;
  - vencimiento y cierre automático por el trabajador, con reloj inyectado;
  - avisos (destinatarios correctos, el actor excluido);
  - módulos (la puerta devuelve 403; los no desactivables se rechazan);
  - configuración (validación);
  - telemetría (fingerprint, reapertura, búfer lleno sin bloquear);
  - exportación (sin secretos);
  - sesiones (no se puede cerrar la actual por `DELETE`, ni la de otro usuario);
  - desactivar el MFA cuando un rol lo exige devuelve 409.
- **Script:** `backup.sh` sigue pasando shellcheck. La prueba de humo de Docker comprueba que un respaldo crea su fila en `backup_runs`.
- **Web** (Vitest + Testing Library):
  - lista y creación de tickets;
  - detalle con acciones según el rol;
  - campana (contador y marcar como leído);
  - Cuenta (sesiones, MFA con QR, export);
  - Módulos (interruptor);
  - el menú oculta los módulos desactivados.
- **Revisión visual:** capturas Playwright con la API simulada, a 390 y 1440 px, en claro y oscuro, de las pantallas nuevas.

## 7. Entrega

- Una rama y un PR a `main`, versión **v0.4.0**: CHANGELOG, `web/package.json` y `VETA_VERSION` en `.env.example`.
- **Migraciones nuevas, todas aditivas:** `00015_helpdesk`, `00016_notifications`, `00017_account_profile`, `00018_modules_settings`, `00019_telemetry`, `00020_backup_runs` y `00021_v040_permissions`. Rollback de la VM: `upgrade.sh` vuelve a la imagen anterior; las tablas nuevas sobran sin romper nada, y el respaldo previo pgBackRest queda como punto de retorno.
- **Despliegue en la VM:** con `upgrade.sh v0.4.0`, cuando el usuario lo autorice. Tras actualizar, se reinstala `backup.sh` (el timer usa el script del repo, así que no hace falta paso extra; el builder lo verifica).

## 8. Qué queda al builder

- Los nombres de archivos y funciones dentro de cada paquete, siguiendo el patrón de `sedes` y `catalog` (`queries.sql` → sqlc `dbq`, `service.go`, `http.go`).
- La biblioteca para el QR. Se acepta una dependencia Go pequeña con licencia permisiva (p. ej. `github.com/skip2/go-qrcode`, MIT, que genera PNG), o generar el SVG con otra. Se registra en el ledger.
- El detalle visual de cada pantalla dentro de los tokens y componentes de la v0.3.0.

## 9. Decisiones tomadas por el agente (revisables)

1. La mesa de ayuda es solo de TIC por ahora (la pregunta quedó sin responder). `owner_role_id` en las categorías deja la puerta abierta a temas de las sedes.
2. Los adjuntos son solo imágenes (las capturas de pantalla) y van por una ruta propia de la mesa con control de visibilidad.
3. El ANS se cuenta en horario laboral, sin festivos; solo la prioridad crítica corre 24/7.
4. Los tickets resueltos se cierran solos a los 7 días; el solicitante puede reabrir dentro de ese plazo.
5. El estado de los respaldos se escribe desde `backup.sh` en una tabla; la web solo lo consulta.
6. El rendimiento es solo de servidor, por patrón de ruta, con retención de 30 días.
7. Desactivar `catalogo` no apaga la API de la tienda pública.
8. El correo de ingreso no se cambia desde Cuenta.
