# Fase 1 — Decisiones tomadas durante la ejecución y pendientes menores

Registro de las decisiones (rulings) que se tomaron al ejecutar
`2026-12-20-fase-1-catalogo-inventario.md` sin consultar, cada una con su
costo si resulta equivocada, y de los hallazgos menores que se dejaron para
después. Rama: `claude/determined-mendel-szse1x`. La revisión final fue una
**autorrevisión** (sin revisor independiente). Revisar y corregir lo que no
corresponda.

## Decisiones previas (cruce de interfaces entre tareas)

| # | Decisión | Costo si es equivocada |
|---|---|---|
| P1 | `bodegas.Service` recibe una interfaz opcional `StockChecker` (inyectada en `serve.go`) para no crear un ciclo con `inventory`. | Una línea de cableado. |
| P2 | `catalog.Service` recibe una interfaz opcional `MovementChecker` por la misma razón. | Igual. |
| P3 | La prueba de ocultar costos sin permiso pasa a la tarea 8 (la tabla `variant_costs` no existe en la 7). | Ninguno. |
| P4 | La instantánea publicada vive en el paquete nuevo `internal/storefront`, con consultas propias de solo lectura. | Un modelo de lectura que mantener al día con el esquema. |
| P5 | El handler de inventario recibe `Can(r, perm, *sede)` como `users.HandlerDeps`. | Ninguno. |

## Decisiones por tarea

| # | Tarea | Decisión | Costo si es equivocada |
|---|---|---|---|
| R1 | 1 | Se actualizó la prueba que fijaba los permisos de `asesor_comercial` de la fase 0. | Ninguno. |
| R2 | 3 | La prueba de `/auth/me` compara permisos sin depender del orden. | Ninguno. |
| R3 | 3 | El volumen de archivos se siembra en el Dockerfile (`mkdir` + `COPY --chown=65532`, la imagen es *distroless*); los temporales van en el mismo directorio. | Error 500 al subir en el primer despliegue (lo detecta el smoke). |
| R4 | 4 | Pruebas extra de bodegas (código duplicado, auditoría, protección de rutas). | Ninguno. |
| R5 | 5 | La búsqueda por SKU de la prueba usa `SOF-0001` (el consecutivo es por categoría). | Ninguno. |
| R6 | 5 | El consecutivo de SKU es un contador por categoría (`categories.last_sku_seq`), no `max+1`, para no repetir SKU al mover productos. Un producto movido recibe consecutivo nuevo; los SKU existentes no cambian. | Huecos en la secuencia. |
| R7 | 5 | `MovementChecker` es por producto (el `item_type` vive en el producto). | Pequeño ajuste de API. |
| R8 | 6 | `valid_from` es fecha civil tal como se escribe; `on` se convierte a Bogotá; tzdata embebido. | Filtro de auditoría por entidad distinto. |
| R9 | 7 | Los errores de validación de catálogo e inventario responden 422 (la fase 0 usa 400); JSON mal formado sigue en 400. | La SPA lee ambos por `error.code`. |
| R10 | 7 | El handler de catálogo se prueba con un *guard* sustituto; `cmd/veta` prueba la protección real. | Cadena real cubierta solo por la prueba de 401. |
| R11 | 7 | `GET` de producto devuelve `ProductView` (variantes con precio vigente e imágenes); `valid_from` opcional (hoy en Bogotá); exportación CSV auditada y segura contra inyección de fórmulas. | Ninguno. |
| R12 | 8 | Los traslados no cambian la cantidad total ni el promedio; las entradas sin costo toman el promedio vigente. | La valorización difiere solo si un traslado cruza una entrada. |
| R13 | 8 | `ImportInitialBalances` recibe una función de permiso por sede; una bodega ajena da 403 y no se aplica nada. | Cambio de firma (solo el handler la usa). |
| R14 | 8 | Desactivar una bodega con existencias o en tránsito da 422 en `active`. | Ninguno. |
| R15 | 8 | Variantes sin movimientos muestran costo `0.0000`. | Ninguno. |
| R16 | 9 | La mitad de `TestSedeScope` de la ruta de existencias se cubre en la tarea 11. | Ninguno. |
| R17 | 9 | Quien crea un ajuste puede rechazarlo (anularlo); solo la aprobación exige otra persona. | Un borrador se puede descartar sin segunda persona (no mueve nada). |
| R18 | 10 | Anular un traslado exige `trasladar` en la sede de **origen**; se bloquean los saldos en orden de bodega para evitar *deadlocks*. | Los usuarios del destino no pueden anular. |
| R19 | 11 | Kardex y valorización reciben las bodegas visibles para el usuario; fechas civiles de Bogotá, `to` inclusivo; tránsito valorizado en el destino; kardex limitado a 5000 filas. | Solo forma de la API. |
| R20 | 12 | La instantánea está en `internal/storefront` y nunca toca tipos de costo. | Ubicación del paquete. |
| R21 | 12 | Se omiten variantes sin precio `PUBLICO` vigente y productos sin variante con precio; `servicio`/`insumo` nunca se publican; disponibilidad por sede recortada a 10; el ETag ignora `generated_at`. | Reglas de publicación. |
| R22 | 12 | Validación de tokens en 422; revocar uno desconocido o ya revocado da 404; archivos internos con `no-cache`. | Solo forma de la API. |
| R23 | 13 | Transacción ambiente en `platform/db` (`WithTx`/`ConnFrom`, `InTx` anidado como *savepoint*): el importador usa `catalog.Service` con una transacción por producto; `--dry-run` revierte todo (las imágenes pueden quedar en disco sin referencia). | Un servicio futuro que lea fuera de `ConnFrom` no vería la transacción. |
| R24 | 13 | Formato de la instantánea y normalización de opciones (`Size`/`Medida` → `Medidas`); variante activa = `available`; producto publicado = alguna variante disponible (D1). | Reclasificar a mano. |
| R25 | 13 | `shopify-snapshot.sh` necesita `jq`; `SHOP_URL` y `MIN_PRODUCTS` configurables. | Instalar `jq`. |
| R26 | 14 | Los tipos públicos van en `internal/storefront/pubapi` (sin pgx); `veta-public` verifica el SHA-256 de cada imagen, sirve solo hashes de la instantánea vigente y guarda la última instantánea buena en memoria y disco. | Ninguno observado. |
| R27 | 14 | `/v1/products`: límite 24 (máx. 100), búsqueda sin acentos ni mayúsculas, orden por `slug`, caché pública 60 s con ETag. | Forma de la API pública. |
| R28 | 14 | `deploy/public` publica 80/443 (ACME) y llega al ERP por Tailscale con la CA de Caddy del ERP (`erp-ca.crt`, ignorado en git). | Cableado del despliegue. |
| R29 | 15 | Nueva ruta `GET /catalog/variants/{id}/prices` (historial de precios). | Una ruta de lectura de más. |
| R30 | 15 | Al crear un producto, la web lo crea y luego fija el precio público; si falla el precio, el producto queda creado y solo se reintenta el precio. | Un producto puede quedar un momento sin precio (no publicado). |
| R31 | 15 | El botón de subir archivo dice «Cargar imagen» («Subir imagen N» es mover hacia arriba). | Solo texto. |
| R32 | 15 | El texto alternativo es obligatorio solo en la web; la API lo acepta vacío (importación). | Un cliente de API puede subir imágenes sin alt. |
| R33 | 15 | Corregido `mockFetch` (codificaba un `Response` como `{}`). | Ninguno. |
| R34 | 16 | `POST /inventory/initial-balances?dry_run=true`: misma validación, no aplica nada, informa `lines`. | Un parámetro que quitar. |
| R35 | 16 | Nueva ruta `GET /catalog/variants?q=` (máx. 20) para elegir variantes por SKU o nombre. | Sin `catalogo.ver` no se pueden elegir variantes. |
| R36 | 16 | Los selectores de bodega usan las sedes de `/auth/me` (cualquier rol); el servidor sigue validando cada bodega. | Una opción que responde 403. |
| R37 | 16 | «En tránsito hacia mi sede» filtra en el navegador. | Una página puede mostrar menos filas que el total. |
| R38 | 16 | Pestañas de la sección dentro de las páginas; el menú lateral conserva un ítem con *fallback* a `/inventario`. | Solo diseño. |
| R39 | 16 | `ApiError` conserva el cuerpo de la respuesta (errores por línea del CSV). | Ninguno. |
| R40 | 17 | Emitir token siempre pide `catalog:read` (único alcance). | Agregar selector cuando haya otro. |
| R41 | 17 | El texto del token vive solo en el estado del componente y se descarta al cerrar. | Ninguno. |
| R42 | 18 | El smoke sube y publica vía `veta import shopify` con la instantánea de prueba, no por la API HTTP (exige sesión con 2FA). | La subida multipart solo la cubren pruebas de Go. |
| R43 | 18 | Corregido el SC2337 previo de `smoke.sh`. | Ninguno. |
| R44 | 18 | `veta admin issue-token` escribe solo el token en stdout. | Ninguno. |
| R45 | 18 | `chore: release v0.2.0` actualiza `.env.example` y agrega `CHANGELOG.md`; **la etiqueta git `v0.2.0` no se creó** (requiere autorización). | Un `git tag` y un push. |
| R46 | 18 | El RED del paso 2 se hizo con la prueba de Go del subcomando; el smoke completo corrió una vez al final y pasó. | Ninguno observado. |

## Revisión final

Autorrevisión por pasadas (seguridad y autorización, alcance por sede,
costos y publicación, pruebas del *Review Focus*, pantallas web).

- Corregido: el plazo de entrega se enviaba con `Number()`; un valor no
  entero borraba el plazo o daba 400 genérico. Prueba RED→GREEN, suite web
  58/58.

## Pendientes menores

- `CategoriesPage` envía `Number(posición) || 0`: una posición no numérica
  queda en 0 sin aviso.
- `ProductPage` vuelve a montar el formulario al recargar: agregar una
  variante o un precio descarta cambios no guardados del formulario.
- `veta-public`: el candado por hash se borra al liberarse; un tercer
  pedido puede descargar la misma imagen en paralelo (descarga duplicada
  inofensiva, escritura atómica).
- «En tránsito hacia mi sede»: el total del paginador cuenta traslados en
  ambas direcciones.
