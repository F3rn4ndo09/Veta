# Changelog

## v0.3.0 — Rediseño visual definitivo

- Sistema de vidrio con tokens semánticos (Playfair + Poppins y paleta
  Supellex sin cambios): tres niveles de vidrio más la barra lateral oscura,
  atmósfera fija y respaldo sólido sin `backdrop-filter`, con transparencia
  reducida o con más contraste.
- Tema claro, oscuro o del sistema (menú de cuenta), guardado en el navegador.
- Movimiento sobrio: solo `transform` y `opacity`, curvas y duraciones
  fijas, entrada de página en cascada; se respeta el movimiento reducido.
- Cargas con la marca: el logotipo SUPELLEX se dibuja y respira en el
  arranque, esqueletos en las listas, monograma en los botones ocupados y una
  línea de progreso arriba para las actualizaciones en segundo plano.
- Barra lateral plegable (expandida o riel de íconos con tooltips) y cajón en
  celular; cabecera de vidrio con búsqueda, sede y menú de cuenta, según la
  distribución de SIGEBOS. «Sistema» pasa a llamarse «Gestión TIC».
- Menú preparado para los módulos de la v0.4.0 en adelante (mesa de ayuda,
  atención al cliente, comunicaciones, panel gerencial, inventario
  tecnológico, cronograma y servidores TIC), aún ocultos.

## v0.2.0 — Fase 1: catálogo, inventario y API pública

- Catálogo: categorías, productos, variantes con SKU `SX-<CAT>-NNNN-VV`,
  precios con historial (lista `PUBLICO`, IVA incluido), imágenes por
  contenido en el volumen `veta-files`, exportación CSV.
- Inventario por bodega: kardex, costo promedio ponderado, ajustes con
  aprobación de otra persona, traslados en dos pasos, saldos iniciales por
  CSV (con revisión previa), valorización.
- Bodegas por sede (`BAQ-PPAL`, `BOG-PPAL`) y permisos de la fase 1.
- Importación offline de Shopify: `deploy/scripts/shopify-snapshot.sh` +
  `veta import shopify --dir [--dry-run]`.
- Tokens de servicio (`Integraciones`, `veta admin issue-token`) y la ruta
  interna `/api/internal/v1/catalog` con el catálogo publicado.
- `veta-public`: binario y despliegue aparte que sirve `/v1` a la web
  pública (contrato en `api/public/openapi.json`).
- Runbook: secciones 14–17 y `docs/ops/fase-1-puesta-en-marcha.md`.

## v0.1.0 — Fase 0: plataforma

- Autenticación con 2FA, usuarios, roles por sede, auditoría, sedes,
  terceros; despliegue en Proxmox con Caddy, pgBackRest y `vzdump`.
