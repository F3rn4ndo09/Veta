# Puesta en marcha de la fase 1 (v0.2.0): catálogo, inventario y API pública

## Objetivo

Pasar la instalación de Veta de v0.1.0 a v0.2.0, cargar el catálogo de
Shopify y los saldos iniciales, y publicar el catálogo en internet con
`veta-public`, con una verificación y un *rollback* por paso.

## Requisitos

- Veta v0.1.0 funcionando según `docs/ops/despliegue-proxmox.md` (pasos 1–8).
- Un respaldo `vzdump` reciente de la VM en `pbs03-veta.sp`.
- Acceso de administrador (`admin_sistema`, con 2FA) en Veta.
- Para el paso 5: un host (VM o LXC) para `veta-public` con Docker y
  Tailscale, un nombre DNS público y acceso al router para abrir 80/443.
- El CSV de saldos iniciales (`sku,bodega,cantidad,costo_unitario`), que se
  arma después del paso 2, cuando ya existen los SKU.

## Pasos

### 1. Actualizar a v0.2.0

```
$ sudo /opt/veta/deploy/scripts/backup.sh full          # anote la etiqueta
$ cd /opt/veta && sudo git fetch --tags && sudo git checkout v0.2.0
$ sudo /opt/veta/deploy/scripts/upgrade.sh v0.2.0
```

**Verificar:**

```
$ curl -ks https://veta.supellex.lan/healthz             # {"status":"ok"}
$ cd /opt/veta/deploy && sudo docker compose ps         # veta, db, caddy: healthy
$ sudo docker volume inspect veta_veta-files --format '{{ .Name }}'
```

En la web aparecen *Catálogo e inventario*, *Bodegas* (Configuración) e
*Integraciones* (Sistema). En *Bodegas* están `BAQ-PPAL` y `BOG-PPAL`.

**Rollback:** `upgrade.sh` vuelve solo a v0.1.0 si algo falla. Para volver
después de terminar: `VETA_VERSION=v0.1.0` en `deploy/.env`,
`sudo deploy/scripts/up.sh`, y restaurar el respaldo del paso 1 como en la
sección 11.2 del runbook (las migraciones 00009–00014 no se deshacen con
`down`).

### 2. Importar el catálogo de Shopify

Siga la sección 15 del runbook: instantánea → `--dry-run` → importación
real → revisión del reporte → reclasificar `item_type`.

**Verificar:**

- El reporte termina sin errores; 121 productos y 195 variantes en total
  (creados + sin cambios).
- En *Catálogo*, un SKU tiene la forma `SX-<CAT>-NNNN-VV` y cada producto
  tiene precio público e imágenes.
- Volver a correr la importación da todo "sin cambios".

**Rollback:** restaurar el respaldo `full` tomado antes de la importación
(sección 11.2, `--set=<ETIQUETA> --type=immediate`). Las imágenes que quedan
en `veta-files` no estorban: son archivos por contenido, sin referencias.

### 3. Cargar saldos iniciales

1. Reclasifique primero como `stock` (o `insumo`) los productos que se
   llevan en bodega; los `bajo_pedido` rechazan existencias.
2. *Catálogo e inventario → Saldos iniciales → Revisar archivo*. Corrija
   cada `línea N: …` del reporte hasta que no haya errores.
3. *Confirmar carga*.

**Verificar:** *Existencias* muestra las cantidades por bodega;
*Valorización* (con `operacion.catalogo.costos`) da el total esperado del
inventario a costo.

**Rollback:** cree un ajuste de salida por las cantidades cargadas (lo
aprueba otra persona), o restaure el respaldo como en el paso 2.

### 4. Emitir el token de `veta-public`

*Sistema → Integraciones → Emitir token*, nombre `veta-public`. Copie el
texto (se muestra **una sola vez**) al gestor de contraseñas.

**Verificar** (desde la VM del ERP, sin dejar el token en el historial de
la shell):

```
$ read -rs VT && curl -ks -o /dev/null -w '%{http_code}\n' \
    -H "Authorization: Bearer $VT" https://veta.supellex.lan/api/internal/v1/catalog; unset VT
```

Responde `200`; sin la cabecera responde `401`.

**Rollback:** *Revocar* el token en *Integraciones*.

### 5. Desplegar `veta-public`

Siga la sección 16 del runbook: host propio, ACL de Tailscale, `erp-ca.crt`,
`.env` con el token del paso 4, `docker compose up -d --build`, DNS público y
reenvío de **solo** 80/443 en el router.

**Verificar** en el host de `veta-public`:

```
$ sudo docker compose ps                                  # veta-public y caddy: healthy
$ sudo docker compose logs --since 5m veta-public         # sincronización sin 401 ni errores TLS
```

**Rollback:** `sudo docker compose down`, quitar el reenvío de puertos y
revocar el token.

### 6. Confirmar desde fuera de la red

Desde un equipo fuera de la LAN y de la tailnet (por ejemplo, con datos
móviles):

```
$ curl -s https://<dominio>/v1/products | jq length
```

**Esperado:** el número de productos publicados y activos en Veta (filtro
*Publicado: Publicados*, *Estado: Activos* en *Catálogo*). Despublique un
producto de prueba y, en menos de dos minutos, el número baja en uno y su
`/v1/products/<slug>` responde 404; vuelva a publicarlo.

## Solución de problemas

| Síntoma | Causa probable | Qué hacer |
|---|---|---|
| `upgrade.sh` se detiene en `rollback image … is not present` | la imagen de v0.1.0 se borró | `git checkout v0.1.0 && sudo docker compose build veta`, luego repita el paso 1 |
| El reporte de importación tiene errores | dato de Shopify que no pasa la validación | lea el producto nombrado, corrija en Shopify o en Veta y repita la importación |
| Saldos iniciales: `el producto no lleva existencias (bajo_pedido)` | falta reclasificar | cambie el tipo a `stock`/`insumo` y revise de nuevo |
| `/v1/products` da 503 o datos viejos | `veta-public` no sincroniza | sección 16 y tabla de problemas del runbook |

## Rollback general

Cada paso tiene el suyo. Para volver todo a v0.1.0: apagar `veta-public`
(paso 5), revocar el token, volver a v0.1.0 y restaurar el respaldo del
paso 1 (sección 11.2), o restaurar el `vzdump` previo de la VM (11.1).
