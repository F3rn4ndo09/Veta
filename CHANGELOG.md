# Changelog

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
