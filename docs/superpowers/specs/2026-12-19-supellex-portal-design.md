# Veta — ERP + CRM + Portal administrativo para Supellex Home

- **Fecha:** 2026-12-19
- **Estado:** borrador para aprobación
- **Repositorio:** `f3rn4ndo09/veta` (hoy vacío; "Veta" se usa como nombre de trabajo del producto — *decisión mía, cambiable*)

Convención: lo marcado **[Decidido]** lo decidió el usuario; **[Propuesta]** es una decisión mía que el usuario puede corregir; **[Constructor]** queda a criterio de quien implemente.

---

## 1. Intención y porqué

Supellex Home es una empresa colombiana de mobiliario de diseño con showrooms en Barranquilla (Calle 76 #74-34) y Bogotá (Calle 81 #8-29). Vende por cuatro líneas: **Shop** (tienda Shopify), **Expert Shopping** (asesoría de compra), **Diseño 360** (proyectos de interiorismo) y **Fabricación especializada**.

Hoy la información está repartida: catálogo y pedidos web en Shopify, contabilidad y facturación electrónica en Siigo Nube, y el resto (leads por WhatsApp, cotizaciones, proyectos, producción) fuera de un sistema común.

**Objetivo [Decidido]:** un solo paquete propio —ERP, CRM y portal administrativo— que:

1. Automatice los procesos **contables** y de **ventas**.
2. Dé **organización administrativa** a la empresa.
3. **Alimente el catálogo público** (productos, precios, fotos, stock).
4. **Reemplace por completo a Siigo Nube**, incluida contabilidad completa y **todos** los documentos electrónicos DIAN.
5. Corra en **infraestructura propia**: Proxmox VE con respaldo en Proxmox Backup Server, para ahorrar licencias y controlar la seguridad.
6. Se vea como la marca, sin cambio visual drástico respecto a supellexhome.com.

Referentes del autor: sus portales **HM Technology** y **SIGEBOS** (portal administrativo con módulos, usuarios y accesos, logs y notificaciones).

## 2. Metas, no-metas y anti-metas

**Metas**
- Ciclo comercial completo en un solo lugar: lead → asesoría → cotización → pedido con anticipo → fabricación o compra → entrega → factura electrónica → recaudo → contabilización automática.
- Contabilidad de partida doble completa bajo normativa colombiana (sección 7).
- Emisión y recepción de todos los documentos del sistema de facturación electrónica DIAN con **software propio** (sección 8).
- ERP como **fuente única de verdad** del catálogo, sincronizado con Shopify.
- Portal con roles y permisos por módulo y acción, auditoría completa y diseño de marca (opción A).

**No-metas [Propuesta]**
- No se reemplaza la web corporativa supellexhome.com: la mantiene Maksuco en su CMS y no expone productos.
- No se reemplaza el checkout de Shopify: el cliente sigue comprando en `shop.supellexhome.com`.
- Una sola empresa (un NIT) con dos sedes. No es multiempresa ni SaaS.
- No hay app móvil nativa: el portal es web responsive.

**Anti-metas** (fracasos aunque "funcione")
- Que la empresa quede **sin poder facturar** en algún momento de la transición.
- Asientos duplicados, descuadrados o editables después de contabilizados.
- Pérdida de datos contables o de documentos electrónicos que la ley obliga a conservar.
- Que las cifras no cuadren con Siigo durante el paralelo y nadie lo note.
- Un portal tan lento o recargado que el equipo vuelva a Excel y WhatsApp.

## 3. Restricciones

- **Normativa DIAN:** anexo técnico de factura electrónica **v1.9** vigente (UBL 2.1, firma XAdES, CUFE/CUDE con SHA-384), habilitación por set de pruebas, ID de software asociado al NIT y certificado de firma digital. Fuentes: [habilitación](https://micrositios.dian.gov.co/sistema-de-facturacion-electronica/proceso-de-registro-y-habilitacion-como-facturador-electronico/), [requerimientos](https://micrositios.dian.gov.co/sistema-de-facturacion-electronica/requerimientos-para-ser-facturador-electronico/), [Oficio 15968/2025](https://normograma.dian.gov.co/dian/compilacion/docs/oficio_dian_15968_2025.htm), [Res. 0165/2023 (documento equivalente)](https://normograma.mintic.gov.co/docs/pdf/resolucion_dian_0165_2023.pdf), [Res. 0013/2021 (nómina)](https://cancilleria.gov.co/normograma/compilacion/docs/resolucion_dian_0013_2021.htm). **El constructor debe trabajar contra los anexos técnicos oficiales vigentes en la fecha de implementación**, no contra este resumen.
- **Infraestructura [Decidido]:** servidor propio con Proxmox VE y respaldo en PBS propio.
- **Equipo pequeño:** el sistema debe poder mantenerlo una sola persona (el autor).
- **Moneda:** COP. Idioma de la interfaz: español.
- **Continuidad:** Siigo Nube sigue operando hasta que la habilitación DIAN propia esté en producción y se haya cuadrado al menos un cierre mensual en paralelo [Propuesta, aceptada implícitamente; confirmar].

## 4. Enfoques considerados

| Enfoque | Resumen | Resultado |
|---|---|---|
| **A. Go + PostgreSQL + React** | Monolito modular propio, un binario, autoalojado | **Elegido [Decidido]** |
| B. Node 24/TypeScript + PostgreSQL + React | Mismo stack que HM Technology | Descartado: el autor prefiere Go por rendimiento, bajo consumo y mantenimiento |
| C. Odoo Community + módulos propios | ERP existente con contabilidad | Descartado: la factura DIAN y la personalización profunda implican licencias y un stack ajeno, contra el objetivo de ahorro y control |

Dirección visual: se comparó **A · barra lateral negra** contra **B · editorial con navegación superior**. Se eligió **A [Decidido]** (lienzo: https://claude.ai/artifact/4dEJcGkwwfU4ATs7PWgBPZ).

## 5. Arquitectura

```mermaid
flowchart LR
  subgraph Proxmox["Proxmox VE · VM Veta"]
    Caddy[Caddy · TLS] --> App[veta · binario Go<br/>API + SPA embebida]
    App --> PG[(PostgreSQL)]
    Worker[veta worker<br/>mismo binario] --> PG
  end
  Users[Equipo Supellex] -- Tailscale / LAN --> Caddy
  Shopify[(Shopify Admin API)] <-- GraphQL + webhooks --> App
  Worker -- SOAP firmado --> DIAN[(Servicios web DIAN)]
  Worker -- SMTP --> Mail[Correo a clientes]
  Tunnel[Túnel o proxy público<br/>solo /webhooks] --> Caddy
  PG -. WAL + base backups .-> Backup[(Respaldo PostgreSQL)]
  Proxmox -. vzdump .-> PBS[(Proxmox Backup Server)]
```

### 5.1 Stack
- **Backend [Decidido: Go]:** versión estable vigente de Go. Router `net/http` estándar (patrones con método, Go ≥ 1.22). Acceso a datos con `pgx` y consultas tipadas con `sqlc`. Migraciones versionadas (`goose` o `golang-migrate` [Constructor]). Logs estructurados con `log/slog`.
- **Base de datos [Propuesta]:** PostgreSQL (versión estable vigente). Montos en `numeric(18,2)`; en Go se manejan con un tipo decimal, nunca con `float64`.
- **Colas y tareas [Propuesta]:** cola transaccional sobre PostgreSQL (p. ej. River) para el envío a la DIAN, la sincronización con Shopify, los correos y la contabilización asíncrona, sin infraestructura extra (sin Redis ni RabbitMQ).
- **Frontend [Propuesta]:** React + TypeScript + Vite + Tailwind CSS v4, compilado y **embebido en el binario Go** (`embed`). Tailwind v4 es el mismo que usa supellexhome.com, así que los tokens de marca pasan tal cual.
- **Despliegue [Propuesta]:** una VM Ubuntu Server LTS en Proxmox con Docker Compose (veta, PostgreSQL y Caddy). El mismo binario corre como `veta serve` y `veta worker`.

### 5.2 Organización del código [Propuesta]
Monolito modular: un paquete por dominio bajo `internal/`, sin importaciones cruzadas a sus tablas. Un módulo habla con otro solo por su interfaz de servicio o por eventos de dominio.

```
cmd/veta/            main: serve | worker | migrate | admin
internal/platform/   config, db, auth, rbac, audit, events, jobs, files, mail
internal/core/       terceros (clientes/proveedores/empleados), sedes, bodegas, numeraciones
internal/catalog/    productos, variantes, listas de precio, imágenes
internal/inventory/  existencias, movimientos, traslados, ajustes, kardex
internal/crm/        leads, oportunidades, actividades, embudo
internal/sales/      cotizaciones, pedidos, anticipos, devoluciones
internal/projects/   proyectos Diseño 360 / Expert Shopping
internal/manufacturing/ listas de materiales, órdenes de producción, maquila
internal/purchasing/ órdenes de compra, recepción, cuentas por pagar
internal/accounting/ PUC, comprobantes, periodos, cierres, reportes
internal/tax/        IVA, retenciones, ICA, exógena
internal/einvoice/   UBL 2.1, firma, CUFE/CUDE/CUNE, cliente SOAP DIAN, RADIAN
internal/payroll/    empleados, novedades, liquidación, prestaciones, nómina electrónica
internal/treasury/   cajas, bancos, recaudos, pagos, conciliación
internal/shopify/    sincronización de catálogo, stock y pedidos
web/                 SPA React
```

### 5.3 Principios transversales
- **Auditoría:** toda escritura registra quién, cuándo, desde dónde y el antes y después, en una tabla de solo inserción.
- **Inmutabilidad contable:** un comprobante contabilizado no se edita ni se borra; se anula con un comprobante de reverso.
- **Idempotencia:** webhooks, envíos a la DIAN y contabilizaciones usan claves de idempotencia, para que un reintento nunca duplique.
- **Eventos de dominio:** p. ej. `sales.invoice_issued` → contabilidad genera el asiento según la plantilla de contabilización. Se escriben en la misma transacción (patrón *outbox*).

## 6. Módulos funcionales

### 6.1 Plataforma
- **Usuarios y autenticación:** contraseñas con Argon2id, sesiones en cookie `HttpOnly`/`Secure`/`SameSite=Strict`, 2FA TOTP obligatorio para roles de finanzas y administración [Propuesta].
- **Roles y permisos:** RBAC por módulo y acción (ver, crear, editar, aprobar, anular, exportar), filtrable por sede. Roles iniciales [Propuesta, a validar]: Gerencia, Administrador del sistema, Asesor comercial, Diseñador (D360), Contador, Auxiliar contable, Producción/Bodega, Compras, Talento humano.
- **Notificaciones:** dentro del portal, y por correo para aprobaciones, rechazos DIAN y vencimientos.
- **Bitácora y configuración:** consulta de la bitácora de auditoría; parámetros de empresa, sedes, resoluciones de numeración, certificados e integraciones.

### 6.2 Terceros (maestro único)
Un tercero (NIT o cédula con dígito de verificación, tipo de persona, responsabilidades fiscales RUT, régimen, municipio DANE, correo de facturación) puede ser a la vez cliente, proveedor y empleado. El maestro lo comparten CRM, ventas, compras, nómina y contabilidad.

### 6.3 Catálogo e inventario
- Producto → variantes con **SKU obligatorio** (los 121 productos actuales de Shopify no tienen SKU: la migración los asigna).
- Categorías alineadas a las colecciones de Shopify (sofás, poltronas, mesas de centro, comedor, sillas, auxiliares, nocheros, camas…), fotos, medidas, materiales y telas, precio base y listas de precio.
- Tipos de ítem: producto de stock, fabricado bajo pedido, servicio (diseño, asesoría, instalación) e insumo de fabricación.
- Inventario por **bodega** (como mínimo una por sede) con kardex, traslados, ajustes con aprobación y costo promedio ponderado [Propuesta].

### 6.4 CRM
- Leads desde WhatsApp (registro manual o asistido en la fase inicial), formulario web, Shopify y showroom.
- Oportunidades por etapas: Lead → Asesoría → Cotizado → Anticipo → Entregado / Perdido, con actividades, recordatorios y asesor asignado.
- Ficha 360 del cliente: cotizaciones, pedidos, proyectos, facturas, cartera e historial.

### 6.5 Ventas
- Cotizaciones con versiones, PDF de marca y vigencia; se convierten en pedido.
- Pedidos con anticipos (recibo de caja), estado de fabricación o compra, despacho y entrega.
- Facturación desde el pedido: factura electrónica (o documento equivalente POS en showroom) más notas crédito y débito y devoluciones.
- Los pedidos de Shopify entran como pedidos del ERP y se facturan igual.

### 6.6 Proyectos (Diseño 360 / Expert Shopping)
Proyecto con cliente, dirección, ambientes, diseñador, fases (levantamiento, propuesta, aprobación, ejecución, entrega), cronograma, cotizaciones por fase y control de costo frente a presupuesto.

### 6.7 Fabricación [Propuesta: se soportan ambas modalidades]
- **Taller propio:** lista de materiales por producto, orden de producción, consumo de insumos, mano de obra y costo real.
- **Maquila con terceros:** orden de compra de fabricación al proveedor, seguimiento y recepción.

### 6.8 Compras y cuentas por pagar
Orden de compra → recepción → factura del proveedor recibida por la DIAN (con eventos RADIAN) o documento soporte, más causación automática, retenciones practicadas y programación de pagos.

### 6.9 Tesorería
Cajas por sede, cuentas bancarias, recibos de caja, comprobantes de egreso, conciliación bancaria por importación de extractos (CSV) y cartera por edades.

## 7. Contabilidad (alcance completo) [Decidido: "todo lo que incluye un software contable"]

- **Plan de cuentas:** PUC colombiano (Decreto 2650/1993) precargado y ampliable a seis o más dígitos, con marcas de NIIF Pymes (Grupo 2) [Propuesta: grupo a confirmar con el contador].
- **Comprobantes:** tipos configurables (ingreso, egreso, nota contable, ventas, compras, nómina, cierre), consecutivos, partida doble validada, y centros de costo (como mínimo por sede y por proyecto).
- **Contabilización automática** de facturas, notas, recibos, egresos, compras, nómina, inventario y producción mediante **plantillas de contabilización** que el contador configura.
- **Periodos:** apertura y cierre mensual con bloqueo, y cierre anual con traslado de resultados.
- **Impuestos:**
  - IVA (19 %, 5 %, excluido, exento).
  - Retención en la fuente (compras, servicios, honorarios, salarios), ReteIVA y ReteICA con tarifas por municipio (Barranquilla y Bogotá difieren).
  - Autorretenciones, si aplican.
  - Tablas de UVT y bases mínimas parametrizadas por año.
- **Reportes:**
  - Libro diario, mayor y balances, auxiliares por cuenta y por tercero.
  - Balance de prueba, estado de situación financiera, estado de resultados y flujo de efectivo.
  - Certificados de retención.
  - Borradores de declaraciones de IVA y retención, e **información exógena** (formatos DIAN del año gravable), exportables.
- **Activos fijos [Propuesta]:** registro y depreciación mensual automática.
- **Conservación:** los libros y soportes se conservan por el plazo legal **[Constructor: verificar plazos vigentes con el contador; diseñar sin borrado]**.

## 8. Documentos electrónicos DIAN [Decidido: todos, con software propio]

| Documento | Uso en Supellex |
|---|---|
| Factura electrónica de venta | Ventas a clientes |
| Nota crédito / nota débito | Devoluciones, descuentos, ajustes |
| Documento equivalente electrónico POS | Ventas en showroom (o se factura el 100 % electrónico; definir con el contador) |
| Documento soporte en adquisiciones a no obligados + nota de ajuste | Compras a personas no facturadoras |
| Nómina electrónica (documento soporte de pago de nómina) + nota de ajuste | Mensual, por empleado |
| Eventos RADIAN (acuse de recibo, recibo del bien, aceptación, reclamo) | Facturas recibidas de proveedores |
| Recepción de facturas de proveedores | Lectura del `AttachedDocument` desde un buzón de correo |

**Requisitos técnicos del módulo `einvoice`:**
- Generar el XML UBL 2.1 según el anexo vigente, con **firma XAdES-EPES** usando el certificado digital de la empresa (PKCS#12 cifrado en reposo; la contraseña va en una variable de entorno o secreto, nunca en el repositorio).
- Calcular CUFE (facturas), CUDE (notas y otros documentos) y CUNE (nómina) con SHA-384, más el código QR.
- Cliente SOAP para los servicios web de la DIAN en ambiente de **habilitación** y de **producción**, con consulta de estado, reintentos y manejo de rechazos.
- Controlar las resoluciones de numeración (prefijos, rangos, vigencia) con alertas de agotamiento.
- Generar la representación gráfica en PDF de marca y enviar por correo el `AttachedDocument`.
- Almacenar de forma inmutable el XML enviado, la respuesta de la DIAN y el PDF.
- **Riesgo técnico principal:** el ecosistema Go tiene poco soporte maduro para XAdES-EPES. **Primera tarea de la fase de facturación: un spike** que firme un documento y lo haga aceptar en el ambiente de habilitación. Si no se logra en Go puro, se aísla la firma en un componente separado (otro lenguaje) detrás de una interfaz `Signer`.

## 9. Nómina

Empleados (contrato, salario, EPS, AFP, ARL y caja, cuenta bancaria), novedades (horas extra, recargos, incapacidades, licencias, vacaciones), liquidación quincenal o mensual [Constructor: parametrizable], seguridad social y parafiscales, prestaciones (cesantías, intereses, prima, vacaciones), provisiones, liquidación de contrato, comprobante de pago, **nómina electrónica** a la DIAN, archivo plano para pago de seguridad social (PILA) [Propuesta: exportación del archivo, no conexión directa con un operador] y contabilización automática.

## 10. Integración con Shopify

- **Dirección [Propuesta]:** el ERP es el maestro del catálogo. Productos, variantes, precios, fotos y stock se publican a Shopify por la **Admin GraphQL API**. Los cambios hechos directamente en Shopify se detectan y se reportan como conflicto; no se sobrescriben en silencio.
- **Pedidos:** webhooks de Shopify (pedido creado, pagado, cancelado o reembolsado) → pedido en el ERP → factura electrónica → contabilización. Se verifica el HMAC de cada webhook.
- **Stock:** cada movimiento de inventario en el ERP actualiza la disponibilidad en Shopify por *location*.
- **Exposición:** solo la ruta `/webhooks/shopify` es pública, mediante un túnel o proxy inverso [Constructor: Cloudflare Tunnel o puerto 443 con Caddy; elegir con el autor]. El portal queda accesible solo por LAN o Tailscale.
- **Migración inicial:** se importan los 121 productos y 195 variantes actuales y se les asigna SKU.

## 11. Diseño visual [Decidido: opción A]

- **Tokens** (de `supellexhome.com/assets/css/supellex.css`):
  - Marca `#77614f`, con escala 50 `#d8cdc4`, 100 `#ccbeb2`, 200 `#c0ae9f`, 300 `#ab9481`, 400 `#9b7f68`, 600 `#4c3e33`, 700 `#342a22` y 800 `#15110e`.
  - Claro `#E2E0DC`, gris suave `#f1efee`, oscuro `#000000`; en modo oscuro, títulos `#E2E0DC` y texto atenuado `#b3b3b3`.
- **Tipografía:** Playfair para títulos y cifras destacadas; Poppins para el texto e interfaz.
- **Layout:**
  - Barra lateral negra con logotipo SUPELLEX en Playfair espaciado y módulos agrupados (Comercial, Operación, Finanzas, Sistema). El ítem activo se marca con fondo `#77614f`.
  - Contenido sobre `#f1efee` en tarjetas blancas con radio de 8 px.
  - Encabezado con búsqueda global, selector de sede, acción principal y usuario.
- **Accesibilidad:** contraste AA (el texto pequeño sobre claro usa `#77614f` o más oscuro, nunca `#9b7f68`), objetivos táctiles ≥ 44 px y navegación por teclado.
- **Referencia viva:** el lienzo enlazado en la sección 4. El modo oscuro es opcional y posterior.

## 12. Infraestructura, seguridad y respaldos [Decidido: Proxmox + PBS]

- **VM dedicada [Propuesta]:** 4 vCPU, 8 GB de RAM y 100 GB en disco NVMe para empezar.
- **Red:** firewall de Proxmox con política de denegar por defecto. Administración por Tailscale. TLS interno con Caddy.
- **Respaldos:**
  - `vzdump` diario de la VM al PBS, con verificación.
  - **Además**, respaldo lógico de PostgreSQL (base backup + archivado WAL, p. ej. pgBackRest) para recuperar a un punto en el tiempo: una instantánea de VM con la base viva no basta para datos contables.
  - **Copia fuera del sitio** (sincronización PBS→PBS en otra sede).
  - Prueba de restauración trimestral documentada.
- **Secretos:** certificado DIAN, tokens de Shopify y credenciales SMTP fuera del repositorio, cifrados y con permisos mínimos.
- **Actualizaciones:** imagen versionada, migraciones con respaldo previo y procedimiento de rollback documentado.

## 13. Fases de entrega [Propuesta, orden acordado]

| Fase | Contenido | Criterio de terminado |
|---|---|---|
| 0 | Plataforma: auth, RBAC, auditoría, terceros, sedes, layout de marca, despliegue en Proxmox con respaldos | El equipo entra, se gestionan usuarios y roles, y se restaura un respaldo con éxito |
| 1 | Catálogo, inventario y sincronización con Shopify | Los 121 productos con SKU, el stock por sede y los cambios se reflejan en Shopify |
| 2 | CRM, cotizaciones y pedidos (con anticipos) | Una venta se sigue de lead a pedido entregado sin Excel |
| 3 | Contabilidad (PUC, comprobantes, plantillas, periodos, reportes) | Un mes cargado cuadra con Siigo en el balance de prueba |
| 4 | Facturación electrónica DIAN (factura, notas, POS, documento soporte, RADIAN) | Set de pruebas aprobado y estado "Habilitado" ante la DIAN |
| 5 | Nómina y nómina electrónica | Una nómina mensual liquidada, transmitida y contabilizada |
| 6 | Compras, fabricación, proyectos D360 y tesorería completa | Un proyecto D360 con costo real frente a presupuesto |
| 7 | Impuestos y exógena, activos fijos, tableros | Borradores de IVA, retención y exógena validados por el contador |
| Corte | Paralelo con Siigo durante al menos un cierre mensual completo → apagar Siigo | Cifras idénticas y aprobación del contador |

Cada fase pasa por su propio plan de implementación antes de construirse.

### 13.1 Transición desde Siigo [Propuesta]
- **Quién factura durante el paralelo:** Siigo sigue emitiendo **todos** los documentos legales hasta el corte. Veta registra las mismas operaciones (pedidos, facturas, recibos) y, en la fase 4, emite solo en el **ambiente de habilitación**. Para comparar cifras, Veta **importa los documentos de Siigo por su API** (facturas, notas, comprobantes) y genera un reporte de diferencias por cuenta y por tercero. Así nunca se factura dos veces y la empresa nunca queda sin poder facturar.
- **Corte:** el primer día de un mes, Veta pasa a producción con **resolución de numeración y prefijo propios**, y Siigo queda en modo consulta hasta vencer su licencia.
- **Migración de datos:** saldos iniciales a la fecha de corte (balance de prueba por cuenta y tercero, cartera y cuentas por pagar abiertas, inventario valorizado, empleados con acumulados del año para prestaciones). El histórico anterior **no se migra transacción por transacción**: se archiva la exportación completa de Siigo (libros, XML y PDF de documentos electrónicos) como soporte legal de solo lectura.
- **Perfil tributario:** todo impuesto, retención, periodicidad de IVA y formato de exógena es **parametrizable** desde la configuración. Los valores concretos (responsabilidades del RUT, si es autorretenedor, agente de ReteICA por municipio, periodicidad de IVA) se cargan en la fase 3 a partir del RUT y la revisión del contador.
- **POS:** se construye el documento equivalente POS (el usuario pidió "todo"), pero queda **activable por sede**. Si el contador decide facturar el 100 % electrónico, simplemente no se activa.

## 14. Pruebas [Propuesta]

- Pruebas unitarias del dominio contable y tributario: cuadre, redondeos, retenciones y bases UVT.
- Vectores de prueba de CUFE, CUDE y CUNE contra ejemplos del anexo técnico.
- Pruebas de integración con PostgreSQL real (contenedor).
- Contratos de webhooks de Shopify con payloads grabados.
- El set de pruebas DIAN en habilitación es la prueba de aceptación de la fase 4.

## 15. Lo que queda para el constructor
- Herramienta de migraciones, librería de colas, estructura interna de cada paquete y versión exacta de Go y PostgreSQL al momento de implementar.
- Diseño detallado del esquema de base de datos por módulo, dentro de su plan de fase.
- Componentes de UI concretos (librería de componentes o propios) respetando los tokens de la sección 11.
- Mecanismo de exposición de webhooks (sección 10), elegido junto con el autor.
