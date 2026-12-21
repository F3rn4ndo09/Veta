# Changelog

## v0.4.0 — Mesa de ayuda, Mi cuenta y Gestión TIC

- Mesa de ayuda TIC: tickets `TIC-AAAA-NNNN` con categoría, prioridad, sede,
  equipo afectado y capturas (hasta 5 imágenes). Estados abierto, en proceso,
  en espera, resuelto, cerrado y cancelado; reapertura hasta 7 días y cierre
  automático a los 7 días de resuelto. ANS por prioridad (respuesta y
  solución) contados en horario laboral o 24/7, con pausa en espera y aviso al
  vencer. «Mis tickets» para todos y «Bandeja» con contadores y filtros para
  quien atiende (`servicio.mesa.atender`); notas internas aparte.
- Avisos en el portal: campana en la cabecera (se consulta cada minuto) y
  página «Avisos»; los leídos se borran a los 90 días.
- Mi cuenta: perfil (nombre, cargo, teléfono), contraseña, verificación en
  dos pasos (activar con QR o desactivar si el rol no la exige), sesiones
  abiertas con cierre individual o de las demás, tema y descarga de sus datos
  en JSON.
- Gestión TIC: Módulos (activar o desactivar Terceros, Catálogo e inventario
  y Mesa de ayuda para toda la empresa), Configuración (empresa, horario
  laboral, categorías y ANS de la mesa), Errores del sistema (servidor,
  navegador y tareas programadas, agrupados), Rendimiento (tiempos por ruta,
  p95 aproximado y solicitudes lentas, 30 días) y Respaldos (estado de las
  ejecuciones de `backup.sh`: al día, atrasado o sin datos).
- Trabajador de fondo dentro del proceso (un solo activo por candado de la
  base): vencimientos y cierre automático de tickets, limpieza de avisos y de
  métricas.
- Usuarios: teléfono y cargo editables.
- Migraciones 00015–00021 y siete permisos nuevos; Gerencia ve errores,
  rendimiento y respaldos.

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
