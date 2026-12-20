# Fase 1 — Catálogo, inventario y API pública: Plan de implementación

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Que Veta sea la fuente única del catálogo. Al terminar, los 121 productos y 195 variantes de Shopify están en Veta con SKU, categoría, precio e imágenes propias; cada bodega lleva existencias con kardex, ajustes aprobados, traslados entre sedes y costo promedio ponderado; y un servicio público aparte (`veta-public`) entrega a la web el catálogo publicado sin exponer el ERP.

**Architecture:** Dos paquetes de dominio nuevos, `internal/catalog` e `internal/inventory`, más `internal/core/bodegas`, `internal/platform/files` (archivos por contenido, en un volumen) e `internal/platform/apitokens` (credenciales de servicio). El ERP expone a `veta-public` una sola ruta interna de solo lectura, `GET /api/internal/v1/catalog`, protegida con token de servicio. Esa ruta devuelve una instantánea del catálogo **publicado**. `veta-public` (binario aparte en `cmd/veta-public`) la descarga cada minuto con `If-None-Match`, la sirve desde memoria bajo `/v1` y guarda en disco las imágenes que pide. Internet nunca dispara consultas al ERP, salvo la primera vez que se pide cada imagen. La importación desde Shopify corre **sin internet dentro del contenedor**. Un script en la VM descarga una instantánea (JSON más imágenes), y `veta import shopify --dir` la carga de forma idempotente.

**Tech Stack:** Todo lo de la fase 0 (Go 1.27, pgx v5.13.0, sqlc, goose v3.30.2, React 19.3, Tailwind 4.3, Vitest 5.1, PostgreSQL 18). Nuevo:
- `github.com/shopspring/decimal` v1.6.0: dinero y cantidades en Go. Nunca `float64`.
- `github.com/getkin/kin-openapi` v0.154.0, **solo en pruebas**, para validar las respuestas de `veta-public` contra `api/public/openapi.json`.

**Spec:** `docs/superpowers/specs/2026-12-19-supellex-portal-design.md`: secciones 5.2, 5.3, 6.3, 10 (catálogo y migración inicial), 11 y 13 (fase 1). Hallazgos pendientes de la fase 0 en `docs/superpowers/plans/2026-12-19-fase-0-decisiones.md`.

## Global Constraints

- Todo lo de *Global Constraints* de la fase 0 sigue vigente: interfaz en español; código, logs y commits en inglés; auditoría de toda escritura en la misma transacción; tokens de marca; texto pequeño nunca en `#9b7f68`; objetivos táctiles ≥ 44 px; `gofmt`, `vet`, `staticcheck` y `shellcheck` limpios.
- **Dinero:** `numeric(18,2)` en COP. **Costo unitario:** `numeric(18,4)`. **Cantidades:** `numeric(14,3)`, porque los insumos se miden en metros de tela. En Go siempre `decimal.Decimal`. En JSON, los montos y cantidades viajan como **cadena** (`"3190000.00"`), nunca como número.
- **SKU obligatorio y único** en cada variante, con formato `^[A-Z0-9][A-Z0-9-]{2,39}$`. El SKU automático tiene la forma `SX-<CAT>-<NNNN>-<VV>`: el código de categoría de 3 letras, un consecutivo de 4 dígitos por categoría y un consecutivo de 2 dígitos por variante. Ejemplo: `SX-SOF-0007-02`.
- **Tipos de ítem** (spec 6.3): `stock`, `bajo_pedido`, `servicio` e `insumo`. Solo `stock` e `insumo` llevan existencias. Los otros dos rechazan los movimientos de inventario.
- **Bodegas:** como mínimo una por sede. Semilla: `BAQ-PPAL` (sede BAQ) y `BOG-PPAL` (sede BOG). Formato de código: `^[A-Z]{3}-[A-Z0-9]{2,10}$`.
- **Existencias nunca negativas** para `stock` e `insumo`. Toda salida bloquea la fila de saldo (`FOR UPDATE`) y rechaza con `ErrInsufficientStock` (409).
- **Costo promedio ponderado global por variante** [Propuesta]: entradas con costo recalculan el promedio, y las salidas y los traslados salen al promedio vigente. Es la misma base de costo que usa Siigo por producto, lo que facilita el cuadre de la fase 3.
- **Precios con IVA incluido** en la lista `PUBLICO` [Propuesta: así los publica hoy Shopify]. Cada producto guarda `tax_rate numeric(5,2)` (por defecto `19.00`) para la fase 3.
- **Datos por sede:** las rutas de inventario de una bodega autorizan con `Can(&bodega.sede_id)`, nunca con `Require` de alcance nulo (pendiente de la fase 0, "Seguridad y autorización").
- **Lo publicado** es lo único que cruza hacia `veta-public`: productos con `published = true` y `active = true`, con sus variantes activas, la lista `PUBLICO` vigente y sus imágenes. **Nunca cruzan** costos, saldos por bodega, terceros ni usuarios.
- **Disponibilidad pública por sede:**
  - `stock`: `in_stock` (bool) y `quantity` (entero, recortado a máximo 10).
  - `bajo_pedido`: `made_to_order: true` y `lead_time_days`.
  - Nunca se exponen cifras por bodega ni costos.
- El ERP **sigue sin salida a internet**: el contenedor `veta` no descarga nada. Todo lo externo entra por instantáneas locales.
- Archivos: solo `image/jpeg`, `image/png` e `image/webp`, detectados por contenido (no por extensión), de máximo 10 MiB. Se nombran por su SHA-256.

## Decisiones de esta fase [Propuesta: revisar antes de ejecutar]

| # | Decisión | Por qué | Costo si es equivocada |
|---|---|---|---|
| D1 | Los productos importados entran como `bajo_pedido`, `published` igual a su `available` en Shopify y `lead_time_days = 30` | Shopify no lleva inventario (0 g y 189 de 195 variantes "disponibles" sin cantidades) | Reclasificar desde la pantalla o con CSV |
| D2 | Categoría única por producto, tomada de las colecciones de Shopify en el orden fijo de la Tarea 13; `coleccion-wanderlust` queda como etiqueta de colección; las etiquetas `Espacio: X` pasan a `spaces[]` | Una venta y un costo se clasifican en una sola categoría | Renombrar o mover categorías |
| D3 | Opciones normalizadas: `Size` y `Medida` → `Medidas`; `Title`/`Default Title` → variante única sin atributos | Hoy hay cuatro nombres distintos para lo mismo | Editar atributos |
| D4 | Traslados en dos pasos: despacho (sale de origen y queda en tránsito) y recepción (entra a destino) | Barranquilla y Bogotá están a días de transporte | Un paso más por traslado |
| D5 | Ajustes con aprobación: los crea quien tiene `ajustar` y los aprueba otra persona con `aprobar` | Spec 6.3: "ajustes con aprobación" | Un paso más por ajuste |
| D6 | `veta-public` tira (pull) de una instantánea; el ERP no empuja | El ERP no abre conexiones salientes ni depende de que la web esté arriba | Hasta 60 s de retraso en publicar |
| D7 | Las imágenes viven en el volumen `veta-files` (lo cubre `vzdump`, no pgBackRest) | Al apagar Shopify mueren las URL de `cdn.shopify.com` | Mover a almacenamiento de objetos más adelante |

## Review Focus

1. **Doble importación o importación interrumpida:** correr `veta import shopify` dos veces, o volver a correrlo tras un corte a mitad, no duplica productos, variantes, imágenes ni SKU. La clave es el `shopify_id`, y cada producto se importa en su propia transacción. Prueba en la Tarea 13.
2. **Dos salidas simultáneas sobre la última unidad:** dos despachos concurrentes de 1 unidad con saldo 1 dejan exactamente uno aplicado y el otro con `ErrInsufficientStock`. El saldo nunca queda en -1. Prueba en la Tarea 8.
3. **Despublicar, desactivar o borrar una imagen no deja rastros públicos:** tras la siguiente sincronización, el producto desaparece de `/v1/products` y su `slug` responde 404. Una imagen de un producto no publicado responde 404 en `veta-public` aunque su hash exista. Prueba en la Tarea 12.
4. **Cantidades y precios mal escritos:** `"1.234,50"`, `"-3"`, `"1e3"`, `"0.0001"` en cantidad y `""` reciben 422 con el campo señalado. Una cantidad con más de 3 decimales se rechaza, no se redondea en silencio. Prueba en la Tarea 8.
5. **Usuario de una sede operando la bodega de otra:** quien tiene `operacion.inventario.ajustar` solo en BAQ recibe 403 al ajustar `BOG-PPAL`, y no ve los saldos de BOG en el listado por bodega. Prueba en la Tarea 9.

---

## Estructura de archivos

```
internal/platform/db/migrations/00009_phase1_permissions.sql   permisos y asignaciones por rol
internal/platform/db/migrations/00010_files.sql                 tabla files
internal/platform/db/migrations/00011_bodegas.sql               bodegas + semilla
internal/platform/db/migrations/00012_catalog.sql               categorías, productos, variantes, precios, imágenes
internal/platform/db/migrations/00013_inventory.sql             saldos, costos, movimientos, ajustes, traslados
internal/platform/db/migrations/00014_api_tokens.sql            tokens de servicio
internal/platform/files/        Store en disco por SHA-256, detección de tipo, HTTP de subida y descarga
internal/platform/apitokens/    emisión, hash, verificación y middleware de tokens de servicio
internal/platform/decimalx/     parseo estricto de cantidades y montos (cadena → decimal.Decimal)
internal/core/bodegas/          bodegas por sede
internal/catalog/               categorías, productos, variantes, SKU, precios, imágenes, instantánea publicada
internal/inventory/             saldos, movimientos, costo promedio, ajustes, traslados, kardex, valorización
internal/importer/shopify/      lectura de la instantánea de Shopify y mapeo a catalog
cmd/veta/import.go              subcomando `veta import shopify --dir <ruta>`
cmd/veta-public/                binario público: sincronización, rutas /v1, caché de imágenes
api/public/openapi.json         contrato de la API pública v1
deploy/scripts/shopify-snapshot.sh   descarga en la VM products.json, colecciones e imágenes
deploy/public/                  Dockerfile y docker-compose.yml de veta-public, Caddyfile público
web/src/pages/catalog/          pantallas de catálogo
web/src/pages/inventory/        pantallas de inventario
web/src/pages/BodegasPage.tsx, IntegrationsPage.tsx
```

Cada paquete de dominio sigue el patrón de la fase 0: `service.go`, `http.go`, `queries.sql` (fuente de sqlc, con su entrada en `sqlc.yaml`) y su `dbq/` generado.

---

### Task 1: Permisos de la fase 1 y asignación por rol

**Files:**
- Create: `internal/platform/db/migrations/00009_phase1_permissions.sql`
- Modify: `internal/platform/rbac/catalog.go`, `cmd/veta/serve_test.go` (la prueba de sincronía del catálogo)
- Test: `internal/platform/rbac/catalog_test.go`

**Interfaces:**
- Produces: constantes `rbac.Permission` y entradas en `rbac.All`:
  - Módulo "Catálogo":
    - `operacion.catalogo.ver` — Ver catálogo
    - `operacion.catalogo.crear` — Crear productos y categorías
    - `operacion.catalogo.editar` — Editar productos, variantes e imágenes
    - `operacion.catalogo.precios` — Cambiar precios
    - `operacion.catalogo.publicar` — Publicar y despublicar en la web
    - `operacion.catalogo.costos` — Ver costos
  - Módulo "Inventario":
    - `operacion.inventario.ver` — Ver existencias y kardex
    - `operacion.inventario.ajustar` — Crear ajustes y saldos iniciales
    - `operacion.inventario.aprobar` — Aprobar o rechazar ajustes
    - `operacion.inventario.trasladar` — Despachar y recibir traslados
  - Módulo "Núcleo":
    - `core.bodegas.ver` — Ver bodegas
    - `core.bodegas.editar` — Crear y editar bodegas
  - Módulo "Sistema":
    - `sistema.integraciones.ver` — Ver integraciones
    - `sistema.integraciones.editar` — Emitir y revocar tokens
- Asignaciones en la migración, por rol (el `admin_sistema` los tiene todos implícitamente):

  | Rol | Permisos |
  |---|---|
  | `gerencia` | Todos los de esta fase, menos `sistema.integraciones.editar` |
  | `produccion_bodega` | `catalogo.ver`, `inventario.ver`, `inventario.ajustar`, `inventario.trasladar`, `bodegas.ver` |
  | `compras` | `catalogo.ver`, `catalogo.costos`, `inventario.ver`, `bodegas.ver` |
  | `asesor_comercial` | `catalogo.ver`, `inventario.ver`, `bodegas.ver` |
  | `disenador` | `catalogo.ver` |
  | `contador` y `auxiliar_contable` | `catalogo.ver`, `catalogo.costos`, `inventario.ver`, `bodegas.ver` |

- [ ] **Step 1: Write the failing tests**
  - `TestCatalog_Phase1Keys`: cada clave de la tabla anterior es `rbac.Valid`.
  - `TestRoleGrants_Phase1`: en una base nueva, `produccion_bodega` tiene `operacion.inventario.ajustar` y no tiene `operacion.inventario.aprobar`; `disenador` no tiene `operacion.inventario.ver`.
- [ ] **Step 2:** Run `go test ./internal/platform/rbac/ ./cmd/veta/` → FAIL.
- [ ] **Step 3: Implement** la migración y el catálogo. Etiquetas exactamente como en la tabla.
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: phase 1 permissions and role grants`

---

### Task 2: Parseo estricto de decimales

**Files:**
- Create: `internal/platform/decimalx/decimalx.go`
- Test: `internal/platform/decimalx/decimalx_test.go`
- Modify: `go.mod` (`github.com/shopspring/decimal v1.6.0`)

**Interfaces:**
- Produces:
  - `decimalx.ParseQuantity(s string) (decimal.Decimal, error)`: acepta solo `^[0-9]+(\.[0-9]{1,3})?$`, con valor > 0.
  - `decimalx.ParseMoney(s string) (decimal.Decimal, error)`: acepta solo `^[0-9]+(\.[0-9]{1,2})?$`, con valor ≥ 0.
  - `decimalx.ParseUnitCost(s string) (decimal.Decimal, error)`: acepta solo `^[0-9]+(\.[0-9]{1,4})?$`, con valor ≥ 0.
  - Los tres devuelven `decimalx.ErrFormat` con mensaje en español.
  - `decimalx.ToNumeric(d) pgtype.Numeric` y `decimalx.FromNumeric(n pgtype.Numeric) (decimal.Decimal, error)`.

- [ ] **Step 1: Write the failing test** `TestParseQuantity`, como tabla:
  - `"2"` → `2`; `"2.5"` → `2.5`; `"0.125"` → `0.125`.
  - Rechazados: `"0"`, `"-3"`, `"1,5"`, `"1.234,50"`, `"1e3"`, `"0.0001"`, `""`, `" 2"`, `"2.0000"`.
- [ ] **Step 2: Write the failing tests** `TestParseMoney` (`"3190000.00"` aceptado; `"3.190.000"` y `"10.999"` rechazados) y `TestNumericRoundTrip` (`"1234567890123456.78"` sobrevive a `ToNumeric` → `FromNumeric` sin pérdida).
- [ ] **Step 3:** Run → FAIL.
- [ ] **Step 4: Implement.**
- [ ] **Step 5:** Run → PASS. Commit `feat: strict decimal parsing for money and quantities`

---

### Task 3: Almacén de archivos por contenido

**Files:**
- Create: `internal/platform/db/migrations/00010_files.sql`, `internal/platform/files/store.go`, `internal/platform/files/http.go`, `internal/platform/files/queries.sql`
- Modify: `internal/platform/config/config.go` (`VETA_FILES_DIR`, por defecto `/var/lib/veta/files`), `cmd/veta/serve.go`, `sqlc.yaml`, `deploy/docker-compose.yml` (volumen `veta-files` montado en `/var/lib/veta/files` del servicio `veta`; la raíz sigue `read_only`)
- Test: `internal/platform/files/store_test.go`

**Interfaces:**
- Produces:
  - Tabla `files(sha256 char(64) pk, content_type text, size bigint, original_name text, width int, height int, created_at, created_by uuid null)`.
  - `files.Store`, creado con `files.NewStore(pool, dir string)`:
    - `Put(ctx, tx pgx.Tx, r io.Reader, originalName string) (File, error)`: lee como máximo 10 MiB + 1 byte; detecta el tipo con `http.DetectContentType`; lee ancho y alto con `image.DecodeConfig` (decodificadores jpeg y png de la biblioteca estándar y webp de `golang.org/x/image/webp`; agregar `golang.org/x/image v0.49.0` a `go.mod`); escribe en `<dir>/<aa>/<sha256>` a un temporal más `rename`. Es idempotente: un hash existente devuelve la fila existente.
    - `Open(ctx, sha string) (io.ReadSeekCloser, File, error)`.
  - Errores: `ErrTooLarge` (413), `ErrUnsupportedType` (415) y `ErrNotFound`.
  - Rutas:
    - `POST /api/v1/files`: multipart, campo `file`, guard `operacion.catalogo.editar`.
    - `GET /api/v1/files/{sha256}`: guard `operacion.catalogo.ver`. Con `ETag` igual al hash y `Cache-Control: private, max-age=31536000, immutable`.

- [ ] **Step 1: Write the failing tests**
  - `TestPut_Dedup`: subir dos veces el mismo PNG devuelve el mismo `sha256` y una sola fila.
  - `TestPut_RejectsByContent`: un PDF renombrado `foto.jpg` → `ErrUnsupportedType`.
  - `TestPut_TooLarge`: 10 MiB + 1 byte → `ErrTooLarge`, sin archivo temporal huérfano en `dir`.
  - `TestServe_ETag`: un `GET` con `If-None-Match: "<sha>"` → 304.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: content-addressed file store for product images`

---

### Task 4: Bodegas

**Files:**
- Create: `internal/platform/db/migrations/00011_bodegas.sql`, `internal/core/bodegas/{service.go,http.go,queries.sql}`
- Modify: `sqlc.yaml`, `cmd/veta/serve.go`
- Test: `internal/core/bodegas/service_test.go`

**Interfaces:**
- Consumes: `testdb.SedeID`, `audit.Record`, `rbac` guard.
- Produces:
  - Tabla `bodegas(id uuid pk, code text unique check (code ~ '^[A-Z]{3}-[A-Z0-9]{2,10}$'), name text, sede_id uuid not null references sedes, active bool default true)`.
  - Semilla: `BAQ-PPAL` "Principal Barranquilla" (BAQ) y `BOG-PPAL` "Principal Bogotá" (BOG).
  - `bodegas.Service`: `List(ctx, includeInactive bool)`, `Get(ctx, id)`, `Create(ctx, in)` y `Update(ctx, id, in)` (el código es inmutable).
  - `bodegas.Bodega{ID, Code, Name, SedeID, SedeCode, Active}`.
  - Rutas `GET|POST /api/v1/bodegas` y `GET|PATCH /api/v1/bodegas/{id}`, con los permisos `core.bodegas.*`.
  - Regla de negocio: no se desactiva una bodega con saldo distinto de cero. Se aplica en la Tarea 8, que agrega la comprobación con `inventory.HasStock`.

- [ ] **Step 1: Write the failing tests**
  - `TestSeed`: `BAQ-PPAL` pertenece a la sede `BAQ` y `BOG-PPAL` a `BOG`.
  - `TestCreate_InvalidCode`: `"baq1"` → error de validación en `code`.
  - `TestCreate_InactiveSede`: crear una bodega en una sede inactiva → error de validación en `sede_id`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: bodegas per sede with seeded principal warehouses`

---

### Task 5: Categorías, productos y variantes con SKU

**Files:**
- Create: `internal/platform/db/migrations/00012_catalog.sql`, `internal/catalog/{category.go,product.go,sku.go,queries.sql}`
- Modify: `sqlc.yaml`
- Test: `internal/catalog/sku_test.go`, `internal/catalog/product_test.go`

**Interfaces:**
- Produces:
  - **Tablas de categorías y productos:**
    - `categories(id, code char(3) unique check (code ~ '^[A-Z]{3}$'), name, parent_id null, position int, active)`, con la semilla de los 12 códigos de la tabla de mapeo de la Tarea 13 más `GEN` "Sin categoría", en ese orden de `position`.
    - `products(id, category_id, name, slug unique check (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'), description text, item_type text check in ('stock','bajo_pedido','servicio','insumo'), unit text default 'und', lead_time_days int null, tax_rate numeric(5,2) default 19.00, materials text, dimensions text, spaces text[], collections text[], published bool default false, active bool default true, shopify_id bigint unique null, sku_seq int not null, created_at, updated_at)`.
  - **Tablas de variantes y precios:**
    - `variants(id, product_id, sku text unique, attributes jsonb not null default '{}', position int, active bool, shopify_id bigint unique null)`.
    - `price_lists(id, code unique, name, includes_tax bool)`, con la semilla `PUBLICO` "Precio público (IVA incluido)" e `includes_tax = true`.
    - `variant_prices(variant_id, price_list_id, price numeric(18,2) check (price >= 0), valid_from date, created_by, primary key (variant_id, price_list_id, valid_from))`.
  - **Tabla de imágenes:** `product_images(id, product_id, variant_id null, file_sha256 references files, position, alt text)`.
  - **Funciones:**
    - `catalog.NextSKU(ctx, tx, categoryCode string) (productSeq int, err error)`: bloquea la categoría y devuelve `max(sku_seq)+1`.
    - `catalog.FormatSKU(cat string, productSeq, variantPos int) string`, que da `SX-SOF-0007-02`.
    - `catalog.ValidSKU(s string) bool`.
    - `catalog.Slugify(name string) string`: minúsculas, sin tildes (`á`→`a`, `ñ`→`n`) y guiones.
  - **`catalog.Service`:**
    - `CreateProduct(ctx, in ProductInput) (Product, error)`: crea el producto con sus variantes en una sola transacción. Asigna SKU automático a las variantes sin SKU y valida los SKU escritos.
    - `UpdateProduct(ctx, id, in ProductPatch)`, `GetProduct(ctx, id)` y `ListProducts(ctx, ProductFilter{Q, CategoryID, ItemType, Published *bool, Active *bool, Limit, Offset}) ([]ProductSummary, int, error)`.
    - `AddVariant(ctx, productID, VariantInput)` y `UpdateVariant(ctx, id, VariantPatch)`.
  - **Errores:**
    - `ErrSKUTaken` y `ErrSlugTaken` (409).
    - `ErrItemTypeLocked` (409): no se cambia el `item_type` entre las clases con existencias (`stock`, `insumo`) y las que no tienen (`bajo_pedido`, `servicio`) si la variante tiene movimientos. La Tarea 8 conecta la comprobación con `inventory.HasMovements`.
  - **Búsqueda:** `pg_trgm` sobre `products.name` y `variants.sku`.

- [ ] **Step 1: Write the failing tests**
  - `TestFormatSKU`: `("SOF",7,2)` → `"SX-SOF-0007-02"`.
  - `TestValidSKU`: acepta `"SX-SOF-0007-02"` y `"ABC"`; rechaza `"sx-sof"`, `"-ABC"` y una cadena de 41 caracteres.
  - `TestSlugify`: `"Sofá Cama Ñandú"` → `"sofa-cama-nandu"`.
  - `TestCreateProduct_AutoSKU`: un producto en `SOF` con 2 variantes sin SKU recibe `SX-SOF-0001-01` y `SX-SOF-0001-02`; el siguiente producto, `SX-SOF-0002-01`.
  - `TestCreateProduct_DuplicateSKU`: un SKU escrito que ya existe → `ErrSKUTaken`, sin crear nada.
  - `TestSearch_BySKUAndName`: `q="0001"` y `q="sofa"` encuentran el producto.
  - `TestUpdate_Audited`: un cambio de nombre deja auditoría con `before.name` y `after.name`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: catalog products and variants with mandatory SKU`

---

### Task 6: Listas de precio y precios vigentes

**Files:**
- Create: `internal/catalog/prices.go`
- Modify: `internal/catalog/queries.sql`
- Test: `internal/catalog/prices_test.go`

**Interfaces:**
- Consumes: `decimalx.ParseMoney`, tablas de la Tarea 5.
- Produces:
  - `catalog.Service.SetPrice(ctx, variantID uuid.UUID, listCode string, price decimal.Decimal, validFrom time.Time) error` (`validFrom` es una fecha civil en `America/Bogota`; la hora se ignora): inserta una fila nueva y nunca edita las anteriores, para que quede historial. La auditoría lleva `before` con el precio vigente y `after` con el nuevo.
  - `catalog.Service.CurrentPrice(ctx, variantID, listCode string, on time.Time) (decimal.Decimal, bool, error)`: la fila con el mayor `valid_from <= on`.
  - Las fechas se evalúan en `America/Bogota`.

- [ ] **Step 1: Write the failing tests**
  - `TestCurrentPrice_History`: con un precio de `"3190000.00"` desde el 2026-12-01 y otro de `"3290000.00"` desde el 2027-01-01, el 2026-12-31 vale 3 190 000 y el 2027-01-01 vale 3 290 000.
  - `TestSetPrice_SameDayReplaces`: dos `SetPrice` con el mismo `valid_from` → el segundo responde 409 `price_exists`. Para corregir un precio se usa otro día o una nueva fila con `valid_from` de hoy.
  - `TestCurrentPrice_BogotaMidnight`: a las 2027-01-01T03:00Z, que en Bogotá son todavía las 22:00 del 31 de diciembre, sigue vigente el precio de diciembre.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: price lists with dated price history`

---

### Task 7: API HTTP del catálogo e imágenes

**Files:**
- Create: `internal/catalog/http.go`, `internal/catalog/images.go`
- Modify: `cmd/veta/serve.go`
- Test: `internal/catalog/http_test.go`

**Interfaces:**
- Consumes: `files.Store` (Tarea 3), `catalog.Service` (Tareas 5 y 6).
- Produces rutas:
  - **Categorías:** `GET|POST /api/v1/catalog/categories` y `PATCH /api/v1/catalog/categories/{id}`.
  - **Productos:**
    - `GET /api/v1/catalog/products`, con `q`, `category_id`, `item_type`, `published`, `active`, `limit` (máximo 100) y `offset` (máximo 10 000).
    - `POST /api/v1/catalog/products`, `GET|PATCH /api/v1/catalog/products/{id}` y `GET /api/v1/catalog/products/export.csv`.
  - **Variantes:** `POST /api/v1/catalog/products/{id}/variants` y `PATCH /api/v1/catalog/variants/{id}`.
  - **Precios:** `PUT /api/v1/catalog/variants/{id}/prices/{list}`, con el cuerpo `{"price":"…","valid_from":"YYYY-MM-DD"}`.
  - **Imágenes:**
    - `POST /api/v1/catalog/products/{id}/images`, con el cuerpo `{"file_sha256","variant_id?","alt"}`.
    - `PUT /api/v1/catalog/products/{id}/images/order`, con un arreglo de IDs.
    - `DELETE /api/v1/catalog/images/{id}`.
  - **Permisos:**
    - Escritura: `crear` para `POST` de productos y categorías; `editar` para el resto.
    - `published` en un PATCH exige `operacion.catalogo.publicar`.
    - Los precios exigen `operacion.catalogo.precios`.
    - Los campos de costo solo aparecen en la respuesta si el usuario tiene `operacion.catalogo.costos`; si no, se omiten.

- [ ] **Step 1: Write the failing tests**
  - `TestPatchPublished_RequiresPublicar`: un usuario con `editar` sin `publicar` → 403 al enviar `{"published":true}`.
  - `TestProduct_HidesCostWithoutPermission`: con `operacion.catalogo.ver`, la respuesta no tiene la clave `avg_cost`; con `operacion.catalogo.costos` sí la tiene. El valor viene de la Tarea 8; mientras tanto la clave se prueba presente o ausente.
  - `TestPrices_RejectBadFormat`: `{"price":"3.190.000"}` → 422 con el campo `price`.
  - `TestExportCSV`: tiene las columnas `sku,product,category,item_type,published,price_publico` y escapa una coma en el nombre.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: catalog HTTP API with images, prices and CSV export`

---

### Task 8: Libro de inventario, saldos y costo promedio

**Files:**
- Create: `internal/platform/db/migrations/00013_inventory.sql`, `internal/inventory/{ledger.go,service.go,queries.sql}`
- Modify: `sqlc.yaml`, `internal/core/bodegas/service.go` (bloqueo de la desactivación con saldo), `internal/catalog/product.go` (`ErrItemTypeLocked`)
- Test: `internal/inventory/ledger_test.go`

**Interfaces:**
- Consumes: `decimalx`, `bodegas`, `catalog`.
- Produces:
  - **Tablas:**
    - `stock_balances(bodega_id, variant_id, on_hand numeric(14,3) check (on_hand >= 0), in_transit numeric(14,3) default 0, primary key (bodega_id, variant_id))`.
    - `variant_costs(variant_id pk, avg_cost numeric(18,4), qty_total numeric(14,3))`.
    - `stock_movements(id bigserial, at timestamptz, bodega_id, variant_id, kind text check in ('saldo_inicial','ajuste_entrada','ajuste_salida','traslado_salida','traslado_entrada'), qty numeric(14,3) signed, unit_cost numeric(18,4), balance_after numeric(14,3), avg_cost_after numeric(18,4), ref_type text, ref_id uuid, user_id uuid)`.
    - `stock_movements` es de solo inserción: tiene el mismo trigger de rechazo que `audit_log`.
  - **`inventory.Ledger.Apply(ctx, tx, Movement{BodegaID, VariantID, Kind, Qty decimal.Decimal (positiva), UnitCost *decimal.Decimal, RefType, RefID}) (MovementResult, error)`:**
    - Bloquea en orden fijo la fila de `stock_balances` y la de `variant_costs` (`ORDER BY` de las claves) para evitar *deadlocks*.
    - Las entradas con costo recalculan el promedio: `avg = (qty_total*avg + qty*cost) / (qty_total + qty)`, redondeado a 4 decimales con *half-even*.
    - Las salidas usan `avg_cost` vigente y nunca lo cambian.
    - Errores: `ErrInsufficientStock`, y `ErrNotStockable` si la variante es `bajo_pedido` o `servicio`.
  - **`inventory.Service`:**
    - `ImportInitialBalances(ctx, r io.Reader) (ImportReport, error)`: CSV `sku,bodega,cantidad,costo_unitario`. Todo o nada; el reporte trae los errores por línea.
    - `HasStock(ctx, bodegaID) (bool, error)` y `HasMovements(ctx, variantID) (bool, error)`.
  - **Ruta:** `POST /api/v1/inventory/initial-balances`, con el CSV en multipart y el permiso `operacion.inventario.ajustar` para cada bodega del archivo.

- [ ] **Step 1: Write the failing tests**
  - `TestAverageCost`: 10 und a 100 → promedio 100; luego 5 und a 130 → promedio 110.0000; una salida de 3 → promedio 110.0000 y saldo 12.
  - `TestNoNegativeStock`: con saldo 2, una salida de 3 → `ErrInsufficientStock` y el saldo sigue en 2.
  - `TestConcurrentLastUnit`: con saldo 1, dos goroutines aplican salida de 1, cada una en su transacción → exactamente un error `ErrInsufficientStock` y saldo final 0.
  - `TestNotStockable`: una variante `bajo_pedido` → `ErrNotStockable`.
  - `TestInitialBalances_AllOrNothing`: un CSV con una línea de SKU inexistente → no se aplica ninguna línea y el reporte dice `línea 3: SKU no existe`.
  - `TestMovements_AppendOnly`: un `UPDATE stock_movements` falla.
  - `TestBodegaDeactivate_WithStock`: desactivar una bodega con saldo → error de validación en `active`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: inventory ledger with weighted average cost and non-negative stock`

---

### Task 9: Ajustes con aprobación

**Files:**
- Create: `internal/inventory/adjustments.go`, `internal/inventory/http.go`
- Modify: migración `00013_inventory.sql` (tablas `adjustments` y `adjustment_lines`), `cmd/veta/serve.go`
- Test: `internal/inventory/adjustments_test.go`

**Interfaces:**
- Produces:
  - **Tablas:**
    - `adjustments(id, number bigserial unique, bodega_id, reason text not null, status text check in ('borrador','aprobado','rechazado'), created_by, created_at, decided_by null, decided_at null, decision_note text)`.
    - `adjustment_lines(adjustment_id, variant_id, direction text check in ('entrada','salida'), qty numeric(14,3), unit_cost numeric(18,4) null)`. `unit_cost` es obligatorio en las entradas.
  - **`inventory.Service`:**
    - `CreateAdjustment(ctx, in)`.
    - `ApproveAdjustment(ctx, id, note)`: aplica todas las líneas con `Ledger.Apply` en una transacción. Si una línea falla, no se aplica ninguna y el ajuste sigue en borrador.
    - `RejectAdjustment(ctx, id, note)`.
  - **Regla:** quien creó el ajuste no lo aprueba (`ErrSelfApproval`, 403).
  - **Rutas:**
    - `GET|POST /api/v1/inventory/adjustments`, `GET /api/v1/inventory/adjustments/{id}` y `POST /api/v1/inventory/adjustments/{id}/approve|reject`.
    - Se autoriza por la sede de la bodega con `Can(&sede)`.

- [ ] **Step 1: Write the failing tests**
  - `TestApprove_AppliesAllOrNothing`: un ajuste con una entrada válida y una salida mayor que el saldo → aprobar da `ErrInsufficientStock`, ningún saldo cambia y el estado sigue en `borrador`.
  - `TestSelfApproval`: el mismo usuario crea y aprueba → `ErrSelfApproval`.
  - `TestSedeScope`: un usuario con `ajustar` solo en BAQ → 403 al crear en `BOG-PPAL`; con `ver` solo en BAQ, `GET /api/v1/inventory/stock?bodega=BOG-PPAL` → 403.
  - `TestEntradaRequiresCost`: una línea de entrada sin `unit_cost` → 422 en `lines[0].unit_cost`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: inventory adjustments with four-eyes approval`

---

### Task 10: Traslados entre bodegas en dos pasos

**Files:**
- Create: `internal/inventory/transfers.go`
- Modify: migración `00013_inventory.sql` (`transfers` y `transfer_lines`), `internal/inventory/http.go`
- Test: `internal/inventory/transfers_test.go`

**Interfaces:**
- Produces:
  - **Tablas:**
    - `transfers(id, number bigserial unique, from_bodega_id, to_bodega_id check (from_bodega_id <> to_bodega_id), status text check in ('despachado','recibido','anulado'), note, dispatched_by, dispatched_at, received_by null, received_at null)`.
    - `transfer_lines(transfer_id, variant_id, qty numeric(14,3))`.
  - **`inventory.Service`:**
    - `Dispatch(ctx, in)`: aplica `traslado_salida` en el origen al costo promedio y suma `in_transit` en el destino.
    - `Receive(ctx, id)`: resta `in_transit` y aplica `traslado_entrada` en el destino con el mismo costo unitario de la salida; no cambia el promedio global.
    - `Cancel(ctx, id)`: solo en estado `despachado`; devuelve las existencias al origen con un `traslado_entrada`.
  - **Permisos:** despachar exige `operacion.inventario.trasladar` en la sede de origen; recibir lo exige en la sede de destino.
  - **Rutas:** `GET|POST /api/v1/inventory/transfers`, `GET /api/v1/inventory/transfers/{id}` y `POST /api/v1/inventory/transfers/{id}/receive|cancel`.

- [ ] **Step 1: Write the failing tests**
  - `TestTransfer_InTransit`: 5 und de BAQ a BOG → BAQ baja 5; BOG `on_hand` sigue igual con `in_transit` 5. Tras recibir, BOG `on_hand` sube 5 e `in_transit` queda en 0. El promedio global no cambia.
  - `TestTransfer_ReceiveTwice`: recibir dos veces → 409 `invalid_status`.
  - `TestTransfer_ReceiveScope`: un usuario de BAQ no puede recibir en BOG (403).
  - `TestTransfer_Cancel`: anular uno despachado devuelve el saldo al origen y deja `in_transit` en 0.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: two-step transfers between bodegas with in-transit stock`

---

### Task 11: Existencias, kardex y valorización

**Files:**
- Create: `internal/inventory/reports.go`
- Modify: `internal/inventory/http.go`, `internal/inventory/queries.sql`
- Test: `internal/inventory/reports_test.go`

**Interfaces:**
- Produces:
  - **Existencias:**
    - `inventory.Service.Stock(ctx, StockFilter{BodegaIDs []uuid.UUID, Q string, OnlyWithStock bool, Limit, Offset})`: devuelve filas con SKU, producto, bodega, `on_hand`, `in_transit` y, solo con `operacion.catalogo.costos`, `avg_cost` y `value`.
    - Ruta: `GET /api/v1/inventory/stock`. Sin `bodega`, devuelve solo las bodegas de las sedes que el usuario puede ver.
  - **Kardex:**
    - `inventory.Service.Kardex(ctx, variantID, bodegaID *uuid.UUID, from, to time.Time)`: movimientos en orden cronológico, con saldo inicial del periodo y saldo final.
    - Rutas: `GET /api/v1/inventory/kardex?variant_id=&bodega_id=&from=&to=` y `GET /api/v1/inventory/kardex.csv`.
  - **Valorización:**
    - `inventory.Service.Valuation(ctx, at time.Time)`: total por bodega y por categoría, que es `on_hand × avg_cost` vigente a esa fecha (reconstruido desde los movimientos).
    - Ruta: `GET /api/v1/inventory/valuation?at=YYYY-MM-DD`, con `operacion.catalogo.costos`.

- [ ] **Step 1: Write the failing tests**
  - `TestKardex_OpeningBalance`: con movimientos el 1, el 10 y el 20, el kardex del 5 al 15 arranca con el saldo del día 4, muestra solo el movimiento del día 10 y cierra con el saldo correcto.
  - `TestValuation_PastDate`: la valorización al día 10 no incluye el movimiento del día 20.
  - `TestStock_ScopedBySede`: un usuario solo de BAQ no ve filas de `BOG-PPAL`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: stock, kardex and inventory valuation reports`

---

### Task 12: Tokens de servicio e instantánea del catálogo publicado

**Files:**
- Create: `internal/platform/db/migrations/00014_api_tokens.sql`, `internal/platform/apitokens/{tokens.go,http.go,queries.sql}`, `internal/catalog/snapshot.go`
- Modify: `cmd/veta/serve.go`, `sqlc.yaml`
- Test: `internal/platform/apitokens/tokens_test.go`, `internal/catalog/snapshot_test.go`

**Interfaces:**
- Produces:
  - **Tokens:**
    - Tabla `api_tokens(id, name text, prefix char(8), token_hash bytea unique, scopes text[], created_by, created_at, last_used_at, revoked_at)`.
    - El token tiene la forma `vt_` + 32 bytes aleatorios en base64url y se muestra **una sola vez**. Se guarda su SHA-256; se compara en tiempo constante.
    - `apitokens.Service`: `Issue(ctx, name string, scopes []string) (plain string, Token, error)`, `Revoke(ctx, id)` y `List(ctx)`.
    - `apitokens.Middleware(svc, scope string) func(http.Handler) http.Handler`: lee `Authorization: Bearer vt_…`, responde 401 si falta o está revocado y 403 si no tiene el `scope`. Actualiza `last_used_at` como máximo una vez por minuto.
    - Único scope de esta fase: `catalog:read`.
    - Rutas de administración: `GET|POST /api/v1/integrations/tokens` y `POST /api/v1/integrations/tokens/{id}/revoke`, con `sistema.integraciones.*`.
  - **Instantánea:**
    - `catalog.Service.PublishedSnapshot(ctx, on time.Time) (Snapshot, string /*etag*/, error)`.
    - `Snapshot{GeneratedAt, Categories []PubCategory, Products []PubProduct}`. Cada `PubProduct` lleva `slug`, `name`, `description`, `category_code`, `materials`, `dimensions`, `spaces`, `collections`, `item_type` (solo `stock` o `bajo_pedido`), `lead_time_days`, `variants[{sku, attributes, price, currency:"COP", availability[{sede_code, in_stock, quantity, made_to_order}]}]` e `images[{sha256, width, height, alt, variant_sku?}]`.
    - `quantity` se recorta a 10. El ETag es el SHA-256 del JSON canónico.
  - **Rutas internas (sin sesión, sin CSRF):**
    - `GET /api/internal/v1/catalog`: con token `catalog:read`, ETag e `If-None-Match` → 304.
    - `GET /api/internal/v1/files/{sha256}`: con token `catalog:read`. Solo sirve hashes que pertenecen a una imagen de un producto publicado; cualquier otro responde 404.

- [ ] **Step 1: Write the failing tests**
  - `TestToken_ShownOnceStoredHashed`: la fila no contiene el texto del token, y `Verify` del texto devuelve el token.
  - `TestToken_Revoked`: un token revocado → 401.
  - `TestSnapshot_OnlyPublished`: un producto `published=false`, uno `active=false` y una variante inactiva no aparecen. El JSON no contiene las claves `avg_cost`, `on_hand`, `bodega` ni `cost`.
  - `TestSnapshot_QuantityCapped`: con 37 und en BAQ, `quantity` vale 10 e `in_stock` vale true.
  - `TestSnapshot_ETagStable`: dos llamadas sin cambios dan el mismo ETag; tras cambiar un precio, cambia.
  - `TestInternalFiles_UnpublishedImage404`: la imagen de un producto despublicado → 404 aunque el hash exista.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: service tokens and published catalog snapshot for veta-public`

---

### Task 13: Importación única desde Shopify

**Files:**
- Create: `deploy/scripts/shopify-snapshot.sh`, `internal/importer/shopify/{model.go,mapping.go,import.go}`, `cmd/veta/import.go`
- Modify: `cmd/veta/main.go` (subcomando `import`)
- Test: `internal/importer/shopify/import_test.go`, con datos de prueba en `internal/importer/shopify/testdata/` (3 productos recortados de la instantánea real: uno sin opciones, uno con `Medidas` y `Color` y uno con `Size`; imágenes PNG de 1×1)

**Interfaces:**
- Produces:
  - **`shopify-snapshot.sh <dir>`** (corre en la VM, con internet):
    - Descarga `https://shop.supellexhome.com/products.json?limit=250&page=N` hasta recibir una página vacía.
    - Descarga `collections.json` y `collections/<handle>/products.json` de cada colección.
    - Descarga cada `images[].src` en `<dir>/images/<id>.<ext>`.
    - Escribe `<dir>/manifest.json` con los conteos y el SHA-256 de cada archivo.
    - Es idempotente (`curl -z`), lleva `set -euo pipefail` y falla si hay menos de 121 productos sin `--allow-fewer`.
  - **`veta import shopify --dir <dir> [--dry-run]`:**
    - Corre con `docker compose run --rm -v <dir>:/import:ro veta import shopify --dir /import`.
    - Imprime el reporte: creados, actualizados, sin cambios, imágenes, SKU asignados y advertencias.
    - Con `--dry-run`, hace todo en una transacción que se revierte.
  - **Mapeo de colecciones a categorías** (handle → código y nombre de categoría). Si un producto está en varias, gana la primera de esta lista:

    | Handle de Shopify | Categoría |
    |---|---|
    | `sofacamas` | `SFC` Sofás cama |
    | `sofas` | `SOF` Sofás |
    | `poltronas` | `POL` Poltronas |
    | `ottoman` | `OTT` Otomanes |
    | `mesas-de-comedor` | `MCO` Mesas de comedor |
    | `mesas-de-centro` | `MCE` Mesas de centro |
    | `mesas-auxiliares` | `MAU` Mesas auxiliares |
    | `consolas` | `CON` Consolas |
    | `nocheros` | `NOC` Nocheros |
    | `camas` | `CAM` Camas |
    | `sillas-de-barra` | `SBA` Sillas de barra |
    | `sillas` | `SIL` Sillas |

    `coleccion-wanderlust` pasa a `collections = {"wanderlust"}`. `todos-los-productos` se ignora. Un producto sin categoría va a `GEN` "Sin categoría" y genera una advertencia.
  - **Reglas de mapeo:**
    - `product_type` y etiquetas: `"Espacio: Sala"` → `spaces += "Sala"`.
    - Opciones normalizadas según D3. Precio: `variants[].price` → lista `PUBLICO` con `valid_from` igual a la fecha de importación.
    - `shopify_id` en el producto y en la variante. El HTML de `body_html` se pasa a texto plano conservando los saltos de párrafo.
    - Las imágenes pasan por `files.Store.Put`. Una imagen con `variant_ids` se asocia a esas variantes.
    - El tipo de ítem y la publicación siguen la decisión D1.
  - **Idempotencia:**
    - Cada producto se importa en su propia transacción, con la clave `shopify_id`.
    - Al reimportar se actualizan nombre, descripción, atributos e imágenes, pero **nunca** el SKU ya asignado, el `item_type`, `published`, ni un precio con la misma fecha.
    - La auditoría registra cada cambio con el actor CLI.

- [ ] **Step 1: Write the failing tests**
  - `TestImport_Fixture`: los 3 productos dan 4 variantes con SKU `SX-<CAT>-NNNN-VV`, categorías según el mapeo, `spaces` sin el prefijo `Espacio: ` y la opción `Size` normalizada a `Medidas`.
  - `TestImport_Idempotent`: importar dos veces da el mismo número de filas en `products`, `variants`, `product_images` y `files`, y la segunda corrida reporta `sin cambios: 3`.
  - `TestImport_ResumeAfterFailure`: con la imagen del tercer producto corrupta, los dos primeros quedan importados y el tercero se reporta con error. Al corregir la imagen y reimportar, solo se crea el tercero.
  - `TestImport_KeepsManualChanges`: si se cambian a mano el `item_type` a `stock` y el SKU, una reimportación no los revierte.
  - `TestImport_DryRun`: `--dry-run` no deja filas.
  - Prueba del script: `shellcheck deploy/scripts/shopify-snapshot.sh` limpio.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: one-time Shopify catalog import from an offline snapshot`

---

### Task 14: Servicio público `veta-public` y contrato OpenAPI

**Files:**
- Create: `cmd/veta-public/{main.go,sync.go,routes.go,images.go}`, `api/public/openapi.json`, `deploy/public/{Dockerfile,docker-compose.yml,Caddyfile,.env.example}`
- Modify: `go.mod` (`github.com/getkin/kin-openapi v0.154.0`, solo pruebas), `.github/workflows/ci.yml` (compila `veta-public`)
- Test: `cmd/veta-public/routes_test.go`, `cmd/veta-public/sync_test.go`

**Interfaces:**
- Consumes: `GET /api/internal/v1/catalog` y `GET /api/internal/v1/files/{sha}` de la Tarea 12.
- Produces:
  - **Configuración por entorno:**
    - `VETA_PUBLIC_UPSTREAM`: `https://veta.supellex.lan` por Tailscale.
    - `VETA_PUBLIC_TOKEN`: token `catalog:read`.
    - `VETA_PUBLIC_CA_FILE`: raíz de la CA de Caddy del ERP.
    - `VETA_PUBLIC_CACHE_DIR`, `VETA_PUBLIC_LISTEN` (`:8090`), `VETA_PUBLIC_ALLOWED_ORIGINS` (lista CORS) y `VETA_PUBLIC_RATE_PER_MIN` (por defecto 120).
  - **Sincronización (`sync.go`):**
    - Al arrancar y cada 60 s, `GET` con `If-None-Match`. Guarda la última instantánea buena en memoria y en `<cache>/snapshot.json`.
    - Si el ERP no responde, sigue sirviendo la última versión conocida, y `/healthz` muestra `stale: true` cuando tiene más de 15 minutos.
    - Sin ninguna instantánea, `/v1/*` responde 503.
  - **Rutas públicas** (solo `GET` y `HEAD`, CORS solo para los orígenes permitidos, limitador por IP con `httpx.RateLimiter`):
    - `GET /v1/categories`.
    - `GET /v1/products`, con `?category=SOF&space=Sala&q=&limit=&offset=` (máximo 100).
    - `GET /v1/products/{slug}`.
    - `GET /v1/images/{sha256}`: la descarga del ERP la primera vez, la guarda en caché y responde `Cache-Control: public, max-age=31536000, immutable`.
    - `GET /healthz`.
    - Todas las respuestas JSON llevan `ETag` derivado del de la instantánea.
  - **`api/public/openapi.json`:** OpenAPI 3.1 que documenta exactamente esas rutas y esquemas, con los montos como `string` y patrón `^[0-9]+\.[0-9]{2}$`.
  - **Despliegue (`deploy/public/`):**
    - Compose con `veta-public` (imagen `distroless`, usuario no root, raíz `read_only`, volumen de caché) y Caddy con TLS público (ACME) para el dominio en `VETA_PUBLIC_HOSTNAME`.
    - Se despliega en una VM o LXC aparte, expuesta a internet, que llega al ERP **solo** por Tailscale (spec 10).

- [ ] **Step 1: Write the failing tests**
  - `TestRoutes_MatchOpenAPI`: con una instantánea de prueba, cada ruta responde un cuerpo que `kin-openapi` valida contra `openapi.json`, y cada ruta del mux está documentada (y viceversa).
  - `TestSync_ServesStaleWhenUpstreamDown`: el upstream responde 200 y luego 500 → `/v1/products` sigue en 200 y `/healthz` reporta `stale` tras 15 min (reloj inyectado).
  - `TestSync_NoSnapshot503`: sin instantánea → 503 `catalog_unavailable`.
  - `TestImages_OnlyFromSnapshot`: un hash que no está en la instantánea → 404 sin consultar el upstream (el upstream falso cuenta 0 llamadas).
  - `TestCORS_AllowedOriginsOnly`: un origen no listado no recibe `Access-Control-Allow-Origin`.
  - `TestMethods_ReadOnly`: `POST /v1/products` → 405.
  - `TestUnpublishedDisappears` (Review Focus 3): tras una nueva instantánea sin el producto, `/v1/products/{slug}` → 404.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS. Además, `go build ./cmd/veta-public` y `docker build -f deploy/public/Dockerfile .` terminan bien.
- [ ] **Step 5: Commit** `feat: veta-public read-only catalog API with OpenAPI contract`

---

### Task 15: Pantallas de catálogo

**Files:**
- Create: `web/src/pages/catalog/{CatalogPage.tsx,ProductPage.tsx,ProductForm.tsx,VariantsEditor.tsx,ImagesEditor.tsx,PricesEditor.tsx,CategoriesPage.tsx}`, con sus `*.test.tsx`
- Modify: `web/src/App.tsx` (rutas), `web/src/layout/nav.ts` (`Catálogo e inventario` habilitado; ítem `/catalogo`)

**Interfaces:**
- Consumes: las rutas de la Tarea 7.
- Produces:
  - **`/catalogo`:** tabla buscable por nombre o SKU, con filtros de categoría, tipo, publicado y activo, y paginación de 20.
  - **`/catalogo/nuevo` y `/catalogo/:id`:**
    - Ficha con datos generales y editor de variantes (atributos clave → valor, SKU editable con la sugerencia automática y activo).
    - Precios con historial.
    - Imágenes con subida, orden por arrastre **y** por botones subir y bajar (accesible por teclado), y texto alternativo obligatorio.
    - Interruptor "Publicado en la web", visible solo con `operacion.catalogo.publicar`.
  - **`/catalogo/categorias`:** CRUD de categorías.
  - Los costos solo se muestran con `operacion.catalogo.costos`.
  - Los montos se muestran con `Intl.NumberFormat('es-CO', {style:'currency', currency:'COP', maximumFractionDigits:0})` y se envían como cadena.

- [ ] **Step 1: Write the failing tests** (Vitest + Testing Library, con `fetch` simulado)
  - `CatalogPage` busca con `q` tras 300 ms sin escribir y muestra `SX-SOF-0001-01`.
  - `ProductForm` muestra el error 422 del campo `price` junto al campo de precio.
  - `ImagesEditor` reordena con el botón "Subir" y envía el nuevo orden.
  - Sin `operacion.catalogo.publicar`, no aparece el interruptor de publicación.
  - `nav.test.ts`: con `operacion.catalogo.ver`, aparece "Catálogo e inventario".
- [ ] **Step 2:** Run `cd web && npm test` → FAIL.
- [ ] **Step 3: Implement** con los componentes de `components/ui.tsx`; sin `style=` en línea (R25).
- [ ] **Step 4:** Run `npm test && npm run typecheck` → PASS.
- [ ] **Step 5: Commit** `feat(web): catalog screens`

---

### Task 16: Pantallas de inventario

**Files:**
- Create: `web/src/pages/inventory/{StockPage.tsx,KardexPage.tsx,AdjustmentsPage.tsx,AdjustmentForm.tsx,TransfersPage.tsx,TransferForm.tsx,InitialBalancesPage.tsx,ValuationPage.tsx}`, con sus `*.test.tsx`
- Modify: `web/src/App.tsx`, `web/src/layout/nav.ts` (pestañas dentro de "Catálogo e inventario": Catálogo, Existencias, Ajustes, Traslados, Kardex y Valorización)

**Interfaces:**
- Consumes: las rutas de las Tareas 8 a 11.
- Produces:
  - **`/inventario`:** existencias por bodega, con selector de bodega limitado a las sedes del usuario.
  - **`/inventario/kardex`:** filtros por SKU, bodega y fechas; exporta a CSV.
  - **`/inventario/ajustes`:** lista por estado, formulario de líneas, y aprobar o rechazar con nota. El botón "Aprobar" se oculta para quien creó el ajuste.
  - **`/inventario/traslados`:** despachar y recibir, con la vista "En tránsito hacia mi sede".
  - **`/inventario/saldos-iniciales`:** carga de CSV con vista previa del reporte por línea antes de confirmar. El servidor valida todo o nada.
  - **`/inventario/valorizacion`:** solo con `operacion.catalogo.costos`.

- [ ] **Step 1: Write the failing tests**
  - `AdjustmentsPage` no muestra "Aprobar" en un ajuste cuyo `created_by` es el usuario actual.
  - `TransfersPage` muestra "Recibir" solo en traslados `despachado` hacia una bodega de la sede del usuario.
  - `InitialBalancesPage` muestra `línea 3: SKU no existe` y no ofrece confirmar.
  - `StockPage` no ofrece bodegas de sedes ajenas.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run `npm test && npm run typecheck` → PASS.
- [ ] **Step 5: Commit** `feat(web): inventory screens`

---

### Task 17: Bodegas e Integraciones en la interfaz

**Files:**
- Create: `web/src/pages/BodegasPage.tsx`, `web/src/pages/IntegrationsPage.tsx`, con sus pruebas
- Modify: `web/src/App.tsx`, `web/src/layout/nav.ts`:
  - "Bodegas" en Configuración, con permiso `core.bodegas.ver`.
  - "Integraciones · Shopify" pasa a "Integraciones", habilitado y con permiso `sistema.integraciones.ver`.

**Interfaces:**
- Consumes: las rutas de las Tareas 4 y 12.
- Produces:
  - **`/bodegas`:** CRUD con el mismo patrón que `SedesPage`.
  - **`/integraciones`:**
    - Lista de tokens: nombre, prefijo, scopes, último uso y estado.
    - "Emitir token" muestra el texto **una sola vez**, con botón de copiar y el aviso "No se volverá a mostrar".
    - "Revocar" pide confirmación.

- [ ] **Step 1: Write the failing tests**
  - Tras emitir un token, el texto aparece; al cerrar el diálogo y reabrir la página, no aparece en ningún lugar del DOM.
  - "Revocar" pide confirmación antes de llamar a la API.
  - `nav.test.ts`: "Integraciones" está habilitado y "Integraciones · Shopify" ya no existe.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat(web): bodegas and integrations screens`

---

### Task 18: Despliegue, runbook y versión v0.2.0

**Files:**
- Modify:
  - `deploy/docker-compose.yml`: volumen `veta-files`, que ya se agregó en la Tarea 3; esta tarea confirma que `smoke.sh` lo crea.
  - `deploy/scripts/smoke.sh`: sube una imagen, la publica y lee `/api/internal/v1/catalog` con un token.
  - `docs/ops/despliegue-proxmox.md`: secciones nuevas.
  - `deploy/.env.example`: `VETA_FILES_DIR`, comentado con su valor por defecto.
- Create: `docs/ops/fase-1-puesta-en-marcha.md`

**Interfaces:**
- Produces:
  - **Secciones nuevas del runbook:**
    - Volumen de archivos y su cobertura en `vzdump`.
    - Importación de Shopify paso a paso: snapshot → `--dry-run` → importación real → revisión del reporte → reclasificar `item_type` → carga de saldos iniciales.
    - Despliegue de `veta-public` en su propia VM o LXC: Tailscale, CA de Caddy, token, DNS público y apertura de solo 80/443 en el router.
    - Rotación de tokens.
  - **Puesta en marcha de la fase 1** (`fase-1-puesta-en-marcha.md`), con verificaciones y *rollback*:
    1. Actualizar con `upgrade.sh v0.2.0`.
    2. Importar Shopify.
    3. Cargar saldos iniciales.
    4. Emitir el token de `veta-public`.
    5. Desplegar `veta-public`.
    6. Confirmar desde fuera de la red: `curl https://<dominio>/v1/products | jq length` da el número de productos publicados.

- [ ] **Step 1: Write the failing test:** `make smoke` agrega la verificación de que `GET /api/internal/v1/catalog` con el token emitido por CLI responde 200 e incluye el producto publicado en la prueba. Agrega también el subcomando `veta admin issue-token --name smoke --scope catalog:read`.
- [ ] **Step 2:** Run `make smoke` → FAIL.
- [ ] **Step 3: Implement** el subcomando, la extensión de `smoke.sh` y la documentación.
- [ ] **Step 4:** Run `make lint test web-test smoke shellcheck` → todo PASS.
- [ ] **Step 5: Commit** `docs: phase 1 rollout runbook and smoke coverage`, luego `chore: release v0.2.0`

---

## Fuera de esta fase (para no perderlo)

- **Pedidos web, reserva de stock y Wompi:** fase 1b. La reserva agregará `reserved` a `stock_balances` y `available = on_hand - reserved`. También queda para la 1b la exención de CSRF diseñada para webhooks (pendiente de la fase 0).
- **Worker y cola transaccional (spec 5.1):** entran cuando haya trabajo asíncrono real (fase 1b o 2). Allí también va la limpieza periódica de sesiones expiradas (pendiente de la fase 0).
- **Listas de precio adicionales** (mayorista, diseñadores) y descuentos: con cotizaciones (fase 2).
- **Consumo de insumos por orden de producción:** fase 6. El `kind` de movimiento se amplía entonces.
- **Contabilización de los movimientos de inventario:** fase 3. Los movimientos ya guardan `unit_cost` y `ref_type/ref_id` para generar los asientos.
- **Pendientes de seguridad de la fase 0:** `actor_kind` en auditoría, dueño distinto de `audit_log`, 2FA ligado a permisos y permiso dedicado para restablecer contraseñas. Se agendan como tareas propias al inicio de la fase 2 si no se resuelven antes.
- **Almacenamiento de imágenes en objeto** (S3 compatible) y miniaturas: cuando el volumen lo justifique.
