# Runbook: despliegue de Veta en Proxmox VE con respaldos verificables

## Objetivo

Dejar Veta funcionando en una VM Ubuntu Server LTS sobre el nodo Proxmox VE
9.3 de Supellex, con estas condiciones:

- Acceso solo desde la LAN (`192.168.40.0/24`) o desde Tailscale. Nunca desde
  internet.
- Tres capas de respaldo:
  1. pgBackRest dentro de la VM: PITR de PostgreSQL.
  2. `vzdump` de la VM completa a pbs03, en el namespace `veta`
     (almacenamiento `pbs03-veta.sp`).
  3. Copia fuera del sitio en `pbs01`, mediante un *sync job* PBS→PBS.
- Una prueba de restauración que se puede repetir.

Las convenciones del documento:

- Los comandos que empiezan con `#` se ejecutan como root en el nodo
  Proxmox o en un PBS. Los que empiezan con `$` se ejecutan en la VM con el
  usuario administrador (con `sudo` cuando se indica).
- Lo que va entre `<…>` es un valor que se reemplaza.
- **(verificar)** marca un comando o una opción que no pudo contrastarse con
  la documentación oficial al escribir este runbook. Confírmelo con `man` o
  `--help` en el equipo antes de usarlo.

## Requisitos

| Elemento | Valor en Supellex |
|---|---|
| Nodo | Proxmox VE 9.3, nodo independiente (sin clúster), 20 hilos, 125 GiB de RAM |
| Almacenamiento de VMs | `zfs01.sp` (zfspool). Está al ~74 % de uso con 52 % de fragmentación |
| Almacenamiento alterno | `freespace.sp` (dir, ~1,4 TB libres) |
| PBS principal | pbs03 (`pbs03.sp` ya conectado). Veta usa el namespace `veta` vía un almacenamiento nuevo, `pbs03-veta.sp` |
| PBS fuera del sitio | pbs01 (`pbs01.sp`): recibe el namespace `veta` por *sync job* (pull) desde pbs03 |
| Red | puente `vmbr0` (`enp4s0`), LAN `192.168.40.0/24`, puerta de enlace `192.168.40.1`, sin VLAN |
| Sedes | pbs01, pbs03 y el nodo están en lugares distintos y se conectan por Tailscale |

Antes de empezar, tenga a mano:

- Una ISO de Ubuntu Server LTS (26.04) en `local:iso/`.
- Una cuenta en la tailnet de Supellex con permiso para agregar equipos y
  editar la política de acceso (ACL) y el DNS.
- El gestor de contraseñas de la empresa, donde se guardarán los secretos de
  `.env` y la clave de cifrado de PBS.
- Una consola del nodo que no dependa de la red (pantalla física, iKVM o la
  consola web abierta) antes de tocar el firewall.

Valores que se deciden al empezar. Anótelos aquí:

| Variable | Significado |
|---|---|
| `<VMID>` | ID libre de la VM, por ejemplo el que devuelve `pvesh get /cluster/nextid` |
| `<IP_LAN_VM>` | IP fija de la VM en `192.168.40.0/24` |
| `<IP_TS_VM>` | IP de Tailscale de la VM (`tailscale ip -4`, paso 4) |
| `<IP_PBS03>`, `<IP_PBS01>` | direcciones de los PBS (las mismas que ya usa `/etc/pve/storage.cfg`) |
| `veta.supellex.lan` | nombre único con el que el personal entra a Veta |

> Este repositorio no guarda IP reales. Escríbalas solo en `deploy/.env` de
> la VM y en el inventario interno.

---

## 1. Crear la VM

1. Revise el espacio libre de `zfs01.sp`. El pool debe quedar por debajo del
   80 % de uso: por encima de ese nivel, ZFS se vuelve lento y se fragmenta
   más.

   ```
   # zpool list -o name,size,alloc,free,frag,cap,health zfs01.sp
   # pvesm status --storage zfs01.sp
   ```

   El disco de Veta es *thin* y crece con el uso real; al principio ocupa unos
   pocos GB. Si `CAP` ya está en 78 % o más, cree el disco en
   `freespace.sp` (paso 1.3, variante B) y planee liberar espacio en
   `zfs01.sp`. Programe este comando en la revisión semanal.

2. Confirme que el almacenamiento crea volúmenes *thin*:

   ```
   # grep -A6 '^zfspool: zfs01.sp' /etc/pve/storage.cfg
   ```

   Si no aparece `sparse 1`, cada disco nuevo reserva su tamaño completo
   (`refreservation`). No cambie esa opción del almacenamiento, porque
   afectaría a los discos de otras VMs. Después del paso 3 quite la reserva
   solo para el disco de Veta:

   ```
   # zfs get -H -o value refreservation <DATASET>/vm-<VMID>-disk-0
   # zfs set refreservation=none <DATASET>/vm-<VMID>-disk-0
   ```

   `<DATASET>` es el valor de `pool` en ese bloque de `storage.cfg`.

3. Cree la VM: 4 vCPU (`cpu host`), 8 GB de RAM sin *ballooning*, disco de 80 GB
   con `discard=on`, agente QEMU, puente `vmbr0` con firewall y arranque
   automático.

   Variante A, en `zfs01.sp`:

   ```
   # qm create <VMID> --name veta --ostype l26 \
       --cpu host --sockets 1 --cores 4 \
       --memory 8192 --balloon 0 \
       --scsihw virtio-scsi-single \
       --scsi0 zfs01.sp:80,discard=on,iothread=1,ssd=1 \
       --net0 virtio,bridge=vmbr0,firewall=1 \
       --ide2 local:iso/<ubuntu-26.04-live-server-amd64.iso>,media=cdrom \
       --boot 'order=scsi0;ide2' \
       --agent enabled=1 \
       --onboot 1
   ```

   Variante B, en `freespace.sp` (directorio): cambie el disco por
   `--scsi0 freespace.sp:80,format=qcow2,discard=on,iothread=1,ssd=1`.

   Verificación:

   ```
   # qm config <VMID>
   ```

   La salida debe incluir `cpu: host`, `cores: 4`, `memory: 8192`,
   `agent: enabled=1`, `discard=on` en `scsi0` y `firewall=1` en `net0`.

## 2. Instalar Ubuntu Server LTS

1. Arranque la VM (`qm start <VMID>`) e instale Ubuntu Server desde la consola
   de Proxmox:
   - IP fija `<IP_LAN_VM>/24`, puerta de enlace `192.168.40.1` y el DNS de la
     LAN.
   - Un usuario administrador sin privilegios de root (por ejemplo `supadmin`).
   - Marque *Install OpenSSH server*. No importe llaves de terceros.
   - No instale *snaps* de Docker. Docker se instala en el paso 4.
2. Después del primer arranque, quite la ISO:

   ```
   # qm set <VMID> --ide2 none
   ```

3. En la VM, instale el agente, las actualizaciones automáticas y la zona
   horaria:

   ```
   $ sudo apt update && sudo apt full-upgrade -y
   $ sudo apt install -y qemu-guest-agent unattended-upgrades
   $ sudo systemctl enable --now qemu-guest-agent
   $ sudo dpkg-reconfigure -plow unattended-upgrades
   $ sudo timedatectl set-timezone America/Bogota
   ```

   La zona horaria importa porque el respaldo de pgBackRest corre a las 02:00
   hora de la VM y el `vzdump` corre a las 03:00 hora del nodo. Ambos deben
   usar `America/Bogota`. En el nodo, compruébelo con `timedatectl`.

   Verificación desde el nodo:

   ```
   # qm agent <VMID> ping && echo agente-ok
   ```

4. Configure SSH solo por llave. Copie primero su llave pública con
   `ssh-copy-id supadmin@<IP_LAN_VM>` y confirme que entra sin contraseña.
   Después:

   ```
   $ sudo tee /etc/ssh/sshd_config.d/10-veta.conf >/dev/null <<'EOF'
   PasswordAuthentication no
   KbdInteractiveAuthentication no
   PermitRootLogin no
   EOF
   $ sudo sshd -t && sudo systemctl reload ssh
   ```

   Verificación desde otro equipo: el comando debe fallar con
   `Permission denied (publickey)`.

   ```
   ssh -o PubkeyAuthentication=no supadmin@<IP_LAN_VM>
   ```

## 3. Firewall de Proxmox para la VM

Solo se permite la entrada a 443 (Veta) y 22 (SSH) desde la LAN
`192.168.40.0/24` y desde el rango de Tailscale `100.64.0.0/10`. Todo lo demás
se descarta.

> **Cuidado: puede perder el acceso al nodo.** Si el firewall de *Datacenter*
> está apagado (es lo normal), al encenderlo se aplica la política de entrada
> por defecto (`DROP`) también al **nodo**. Entonces el acceso a la interfaz
> web (8006) y a SSH queda limitado a la red local, y se puede cortar el acceso
> que hoy entra por Tailscale. Antes de seguir:
> - Tenga abierta una consola que no dependa de la red.
> - Haga una copia: `cp -a /etc/pve/firewall /root/firewall.bak.$(date +%F)`
>   (si el directorio no existe, no hay nada que respaldar).
> - Mantenga `policy_in: ACCEPT` a nivel de Datacenter, como se indica abajo.
>   Así el comportamiento del nodo no cambia y solo la VM queda filtrada.
>
> **Rollback:** ponga `enable: 0` en `/etc/pve/firewall/cluster.fw` o restaure
> la copia. `pve-firewall` aplica el cambio en segundos.

1. Revise lo que ya existe y haga la copia:

   ```
   # cp -a /etc/pve/firewall /root/firewall.bak.$(date +%F) 2>/dev/null; ls -l /root/firewall.bak.*
   # cat /etc/pve/firewall/cluster.fw 2>/dev/null
   # cat /etc/pve/nodes/$(hostname)/host.fw 2>/dev/null
   # pve-firewall status
   # grep -l '^enable: 1' /etc/pve/firewall/*.fw 2>/dev/null   # firewalls de guests "dormidos"
   # grep -l 'firewall=1' /etc/pve/qemu-server/*.conf /etc/pve/lxc/*.conf 2>/dev/null
   ```

   > **Atención:** mientras el firewall de Datacenter está apagado, los
   > archivos `/etc/pve/firewall/<VMID>.fw` de **otras** VMs y contenedores no
   > hacen nada. Al encenderlo (paso 2), **se activan todos a la vez**, con sus
   > políticas (por ejemplo `policy_in: DROP`) en cada interfaz que tenga
   > `firewall=1`. Revise cada archivo que listó el comando anterior. Si no
   > está seguro de alguno, ponga en él `enable: 0` **antes** del paso 2.

2. Encienda el firewall de Datacenter sin cambiar el tráfico del nodo.
   **No sobrescriba** `cluster.fw` si ya existe: puede contener reglas,
   IPSets o alias que otras configuraciones usan.
   - Si **no** existe:

     ```
     # printf '[OPTIONS]\nenable: 1\npolicy_in: ACCEPT\npolicy_out: ACCEPT\n' >/etc/pve/firewall/cluster.fw
     ```

   - Si **ya** existe, edítelo (`nano /etc/pve/firewall/cluster.fw`). En la
     sección `[OPTIONS]` (créela al principio del archivo si no está), deje
     `enable: 1` y `policy_in: ACCEPT`. Si `policy_in` ya tenía otro valor,
     anótelo: alguien lo decidió a propósito y no debe cambiarse sin
     revisar las reglas del nodo.

   Verificación: `pve-firewall status` dice `enabled/running`. Desde la
   tailnet, la interfaz web del nodo (8006) sigue respondiendo.

3. Cree el firewall de la VM:

   ```
   # cat >/etc/pve/firewall/<VMID>.fw <<'EOF'
   [OPTIONS]
   enable: 1
   policy_in: DROP
   policy_out: ACCEPT

   [RULES]
   IN ACCEPT -source 192.168.40.0/24 -p tcp -dport 443 # Veta LAN
   IN ACCEPT -source 100.64.0.0/10 -p tcp -dport 443 # Veta Tailscale
   IN ACCEPT -source 192.168.40.0/24 -p tcp -dport 22 # SSH LAN
   IN ACCEPT -source 100.64.0.0/10 -p tcp -dport 22 # SSH Tailscale
   EOF
   ```

   El tráfico de respuesta a conexiones que la VM inicia (actualizaciones,
   Docker Hub, el control de Tailscale) sigue permitido: el firewall es
   *stateful*.

4. Verificación:

   ```
   # pve-firewall compile | grep -A12 'tap<VMID>i0'   # (verificar) muestra las reglas de la VM
   ```

   Desde un equipo de la LAN: `nc -vz <IP_LAN_VM> 22` funciona y
   `nc -vz <IP_LAN_VM> 5432` falla por tiempo de espera.

**Cómo encaja Tailscale con este firewall.** El tráfico de la tailnet llega a
la VM cifrado dentro de WireGuard (UDP), con la IP pública o LAN del otro
extremo. Por eso el firewall de Proxmox **no ve** las IP `100.x` de los
clientes, y las reglas `100.64.0.0/10` solo aplican a tráfico que entra por un
*subnet router* de Tailscale en la LAN. Quién llega a la VM por Tailscale se
controla en la **política de acceso de Tailscale**:

```jsonc
// Fragmento de la política de la tailnet (consola de Tailscale → Access controls).
// Etiquete la VM como tag:veta al conectarla (paso 4).
"tagOwners": { "tag:veta": ["autogroup:admin"] },
"grants": [
  { "src": ["group:supellex"], "dst": ["tag:veta"], "ip": ["tcp:443"] },
  { "src": ["group:ti"],       "dst": ["tag:veta"], "ip": ["tcp:22", "tcp:443"] }
]
```

Además, Caddy publica 443 solo en `<IP_LAN_VM>` y `<IP_TS_VM>`, y PostgreSQL
no publica ningún puerto. Sin políticas de entrada (como está hoy), la VM
abre conexiones directas de Tailscale perforando el NAT, o usa los relés DERP.
No hace falta abrir UDP 41641 de entrada.

## 4. Instalar Docker y Tailscale

1. Instale Docker Engine con el plugin compose v2 desde el repositorio
   oficial de Docker. Siga https://docs.docker.com/engine/install/ubuntu/
   **(verificar)** la versión vigente de esos pasos:

   ```
   $ sudo apt install -y ca-certificates curl
   $ sudo install -m 0755 -d /etc/apt/keyrings
   $ sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
   $ echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $(. /etc/os-release && echo "$VERSION_CODENAME") stable" | sudo tee /etc/apt/sources.list.d/docker.list
   $ sudo apt update && sudo apt install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
   $ docker compose version
   ```

   No agregue `supadmin` al grupo `docker`: ese grupo equivale a root. Use
   `sudo` con los comandos de Docker.

2. Instale Tailscale y conecte la VM con la etiqueta `tag:veta`. Para los
   pasos vigentes, vea https://tailscale.com/kb/1031/install-linux
   **(verificar)**:

   ```
   $ curl -fsSL https://tailscale.com/install.sh | sh
   $ sudo tailscale up --advertise-tags=tag:veta
   $ tailscale ip -4        # anote <IP_TS_VM>
   ```

   En la consola de Tailscale, **desactive la expiración de la llave** de esta
   máquina. Si no, la VM se cae de la tailnet a los 180 días.

3. Permita que Docker publique el puerto en la IP de Tailscale aunque
   `tailscaled` todavía no haya subido al arrancar la VM. Sin esto, Caddy puede
   fallar con `cannot assign requested address` después de un reinicio:

   ```
   $ echo 'net.ipv4.ip_nonlocal_bind = 1' | sudo tee /etc/sysctl.d/60-veta-nonlocal-bind.conf
   $ sudo sysctl --system | grep nonlocal
   ```

   (verificar) Después del primer reinicio (paso 5.6), compruebe con
   `sudo ss -ltnp | grep ':443'` que 443 escucha en las dos IP.

4. Configure el DNS dividido para que el nombre único `veta.supellex.lan`
   lleve a cada usuario a la IP correcta:
   - **LAN:** en el DNS de la LAN (el router o el servidor DNS de
     `192.168.40.0/24`), cree un registro A `veta.supellex.lan → <IP_LAN_VM>`.
   - **Tailscale:** en la consola de Tailscale, en *DNS → Nameservers → Add
     nameserver → Custom*, marque *Restrict to domain* `supellex.lan` y use un
     servidor que responda `veta.supellex.lan → <IP_TS_VM>`. Si el DNS de la
     LAN no puede dar respuestas distintas según el origen, use un `dnsmasq`
     en la propia VM que escuche solo en la IP de Tailscale (verificar):

     ```
     $ sudo apt install -y dnsmasq-base
     $ sudo tee /etc/systemd/system/veta-dns.service >/dev/null <<'EOF'
     [Unit]
     Description=Split DNS for Veta on the Tailscale address
     After=tailscaled.service
     Wants=tailscaled.service
     [Service]
     ExecStart=/bin/sh -c 'exec /usr/sbin/dnsmasq --keep-in-foreground --no-resolv --no-hosts --bind-interfaces --listen-address="$(tailscale ip -4)" --address=/veta.supellex.lan/"$(tailscale ip -4)"'
     Restart=on-failure
     [Install]
     WantedBy=multi-user.target
     EOF
     $ sudo systemctl daemon-reload && sudo systemctl enable --now veta-dns
     ```

     Después, en la consola, use `<IP_TS_VM>` como *nameserver* del dominio
     `supellex.lan` y agregue `udp:53` a la regla de `group:supellex` en la
     política.
   - **La otra sede:** si no hay un enlace sitio a sitio entre las LAN, el
     personal de la otra sede entra por Tailscale (cliente en cada equipo) o
     por un *subnet router* de Tailscale instalado en esa sede. Con el subnet
     router, el tráfico llega con origen `100.64.0.0/10` o con la LAN remota,
     según la configuración de SNAT del router. Si llega con la LAN remota,
     agregue esa red al firewall del paso 3.

   Verificación desde un equipo de la LAN y desde uno con Tailscale:

   ```
   nslookup veta.supellex.lan
   ```

## 5. Configurar `.env` y levantar el stack

1. Clone el repositorio en `/opt/veta` y fije la versión a desplegar:

   ```
   $ sudo git clone https://github.com/f3rn4ndo09/veta.git /opt/veta
   $ cd /opt/veta && sudo git checkout <vX.Y.Z>
   ```

2. Cree `deploy/.env` desde la plantilla, con permisos 600:

   ```
   $ cd /opt/veta/deploy
   $ sudo install -m 600 -o root -g root .env.example .env
   $ openssl rand -hex 32       # → VETA_DB_PASSWORD
   $ openssl rand -base64 32    # → VETA_ENCRYPTION_KEY
   $ sudoedit .env
   ```

   Complete:
   - `VETA_VERSION=<vX.Y.Z>`.
   - `VETA_DB_PASSWORD` y `VETA_ENCRYPTION_KEY`. Guarde **los dos** en el
     gestor de contraseñas. Sin `VETA_ENCRYPTION_KEY` no se pueden leer los
     secretos TOTP: habría que reiniciar el 2FA de todos los usuarios.
   - `VETA_HOSTNAME=veta.supellex.lan`.
   - `VETA_BIND_IP_LAN=<IP_LAN_VM>` y `VETA_BIND_IP_TS=<IP_TS_VM>`. Si deja
     `VETA_BIND_IP_LAN` vacío, el acceso es **solo por Tailscale** y 443 se
     publica en `127.0.0.1` en lugar de la LAN.
   - `VETA_EDGE_SUBNET` y `VETA_CADDY_IP` solo cambian si `172.30.250.0/28`
     choca con alguna red de Supellex. Son la subred de la red interna
     `proxy` (solo Caddy y Veta) y la IP fija de Caddy en ella.
     `VETA_TRUSTED_PROXIES` se arma con `VETA_CADDY_IP`: Veta toma la IP del
     cliente desde `X-Forwarded-For` solo si la petición viene de Caddy.
     Veta (y `migrate`) solo están en redes internas (`backend` con la base
     de datos, `proxy` con Caddy): no tienen salida a internet. Solo Caddy
     está además en `edge`, la red que publica el puerto 443.
   - `VETA_LOGIN_RATE_PER_MIN` y `VETA_LOGIN_RATE_BURST` (por defecto 10 y
     10): cuántas peticiones por minuto puede hacer cada IP a inicio de
     sesión, verificación en dos pasos y cambio de contraseña. Al pasarse,
     Veta responde 429 («Demasiados intentos») y registra en la bitácora
     `auth.rate_limited`, una vez por episodio. El contador vive en memoria
     y se pierde al reiniciar el contenedor.

   Verificación (las dos líneas deben dar el resultado indicado):

   ```
   $ stat -c '%a %U' .env                 # → 600 root
   $ sudo grep -c '=CHANGE_ME$' .env      # → 0
   ```

3. Instale `jq` (lo usan los scripts de `deploy/scripts/`):

   ```
   $ sudo apt install -y jq
   ```

4. Construya las imágenes y levante el stack **siempre con `up.sh`**, no con
   un `docker compose up -d` suelto. `up.sh` primero revisa:
   - que `.env` exista y tenga modo 600;
   - que no queden `CHANGE_ME`;
   - que las direcciones de publicación no sean `0.0.0.0`.

   Después levanta el stack y espera a que Veta y Caddy estén sanos. La
   imagen de `db` es Ubuntu 26.04 con `postgresql-18` y `pgbackrest` del
   archivo de Ubuntu. El orden de arranque es: `db` sano → `migrate`
   (`veta migrate up`, una sola vez) → `veta` → `caddy`.

   ```
   $ sudo /opt/veta/deploy/scripts/up.sh --build
   $ sudo docker compose ps
   ```

   Verificación: la salida termina en `==> stack up and healthy`. `db`, `veta`
   y `caddy` aparecen como `running (healthy)` y `migrate` como `exited (0)`.

   ```
   $ curl -sS --resolve veta.supellex.lan:443:<IP_LAN_VM> -k https://veta.supellex.lan/healthz
   {"status":"ok"}
   $ curl -sS --resolve veta.supellex.lan:443:<IP_TS_VM> -k https://veta.supellex.lan/healthz
   {"status":"ok"}
   ```

   Si `db` arranca después de una restauración y la recuperación de WAL dura
   más que la ventana del *healthcheck* (unos 110 s), `migrate` y `veta` no
   arrancan. Espere a que `docker compose logs db` deje de mostrar
   `waiting for recovery to finish` y vuelva a ejecutar `up.sh`.

5. Instale el certificado raíz de Caddy en los equipos (ver
   [Certificado raíz de Caddy](#certificado-raíz-de-caddy-tls-internal)).

6. Reinicie la VM una vez (`sudo reboot`) y repita las dos verificaciones de
   `curl`. Así se comprueba que todo sube solo, incluida la IP de Tailscale.

## 6. Crear el primer administrador

```
$ cd /opt/veta/deploy
$ sudo docker compose run --rm veta admin create-user \
    --email <correo>@supellex.co --name "<Nombre Apellido>" --role admin_sistema
```

El comando pide la contraseña sin mostrarla (mínimo 12 caracteres) y responde
`usuario creado: …`. Queda registrado en `audit_log`.

Después:

1. Entre por `https://veta.supellex.lan`. El rol **admin_sistema exige 2FA**:
   en el primer ingreso, Veta pide **activar la verificación en dos pasos**
   (código QR + código de confirmación) y muestra los códigos de recuperación
   **una sola vez**. Guárdelos en el gestor de contraseñas. Las rutas de
   administración no funcionan hasta terminar este paso.
2. Cree a los demás usuarios desde *Usuarios*. Al asignar roles, tenga en
   cuenta que **SetRoles reemplaza el conjunto completo de roles** del usuario
   (no agrega). Envíe siempre la lista completa, con la sede de cada rol.
   Veta **rechaza las sedes inactivas**. El sistema tampoco deja desactivar ni
   quitar `admin_sistema` al último administrador activo.
3. Cree un segundo administrador (con 2FA) para no depender de una sola
   persona.

### 6.1 Contraseñas y recuperación de acceso

- Cada usuario cambia su contraseña en *Cambiar contraseña* (enlace junto a
  su avatar, arriba a la derecha). Debe escribir la actual; al cambiarla se
  cierran sus demás sesiones.
- Un administrador (o quien tenga `sistema.usuarios.editar` y cubra los
  permisos del usuario) la restablece en *Usuarios → Gestionar →
  Restablecer contraseña*. Se cierran todas las sesiones del usuario y se
  quita el bloqueo por intentos fallidos. Solo `admin_sistema` puede
  restablecer la de otro administrador. Entregue la contraseña nueva por un
  canal seguro y pida al usuario cambiarla al entrar.
- **Si ningún administrador puede entrar** (olvidó la contraseña o perdió el
  teléfono y los códigos de recuperación), use la consola de la VM:

  ```
  $ cd /opt/veta/deploy
  $ sudo docker compose run --rm veta admin reset-password --email <correo>@supellex.co
  $ sudo docker compose run --rm veta admin reset-mfa --email <correo>@supellex.co
  ```

  `reset-password` pide la contraseña nueva dos veces sin mostrarla (o la
  lee de la entrada estándar, una línea), quita el bloqueo y cierra todas
  las sesiones del usuario. `reset-mfa` desactiva su 2FA y cierra sus
  sesiones; en el siguiente ingreso Veta le pide activarla de nuevo. Ambos
  quedan en la bitácora con el actor **CLI** (`user.password_reset`,
  `auth.mfa_disabled`). Solo quien tiene acceso de administrador a la VM
  puede usarlos: trate ese acceso como el de un `admin_sistema`.

## 7. Respaldos dentro de la VM: pgBackRest

PostgreSQL archiva cada WAL en el repositorio de pgBackRest (volumen
`pgbackrest-repo`, `archive_command = 'pgbackrest --stanza=veta archive-push %p'`).
`archive_timeout = 60` limita la pérdida de datos en un PITR a cerca de un
minuto.

| Qué | Cuándo | Dónde |
|---|---|---|
| `backup.sh full` (+ `pgbackrest verify`) | domingos a las 02:00 | `veta-backup.timer` |
| `backup.sh diff` (+ `pgbackrest verify`) | lunes a sábado a las 02:00 | `veta-backup.timer` |
| `backup-check.sh` | todos los días a las 07:00 | `veta-backup-check.timer` |
| Alerta si falla cualquiera de los dos | al fallar | `veta-alert@.service` → `alert.sh` |
| Retención | completos por **28 días** (`repo1-retention-full-type=time`, `repo1-retention-full=28`) | `deploy/postgres/pgbackrest.conf` |

**Retención.** Con `repo1-retention-full-type=count`, el valor por defecto,
`repo1-retention-full` contaría *respaldos completos*. Entonces el completo
extra que hace `upgrade.sh` antes de cada actualización ocuparía un lugar y
acortaría la ventana de PITR. Por eso la retención se cuenta en días. Los
diferenciales y el WAL vencen junto con su completo. Mantenga espacio para la
retención más un completo (`df -h` en la VM y `pgbackrest info`).

**Pérdida de datos aceptada (RPO).**
- Dentro de la VM: alrededor de 1 minuto (WAL archivado cada 60 s).
- Fuera de la VM: hasta **24 horas**. El repositorio de pgBackRest vive en el
  disco de la VM y sale de ella solo con el `vzdump` nocturno (paso 8) y el
  *sync* a pbs01 (paso 9). Si el disco de la VM y el nodo se pierden a la vez,
  se pierde lo hecho desde las 03:00.
- Mejora futura opcional: un segundo repositorio `repo2` fuera de la VM, por
  ejemplo un almacenamiento S3 compatible o SFTP en otra sede, alcanzable
  por Tailscale. Así el WAL sale de la VM cada minuto y el RPO fuera de sitio
  baja a minutos. Requiere cambiar `pgbackrest.conf` y volver a probar
  `restore-test.sh`.

1. Instale los timers y la alerta:

   ```
   $ sudo cp /opt/veta/deploy/systemd/veta-*.service /opt/veta/deploy/systemd/veta-*.timer /etc/systemd/system/
   $ sudo systemctl daemon-reload
   $ sudo systemctl enable --now veta-backup.timer veta-backup-check.timer
   $ systemctl list-timers 'veta-*'
   ```

2. Configure el destino de las alertas. Cuando `veta-backup.service` o
   `veta-backup-check.service` fallan, `alert.sh` siempre escribe en el
   journal (`journalctl -t veta-alert`). Además, si `VETA_ALERT_WEBHOOK` está
   definida en `deploy/.env`, envía un POST con el texto. Por ejemplo, a un
   tema de un ntfy propio alcanzable por Tailscale, al que se suscribe el
   celular del responsable. El token, si lo hay, va solo en `.env`.
   Pruebe la alerta y el chequeo:

   ```
   $ sudo systemctl start veta-alert@prueba.service
   $ journalctl -t veta-alert -n 5              # debe aparecer "prueba FAILED"
   $ sudo systemctl start veta-backup-check.service && systemctl status veta-backup-check.service --no-pager
   ```

   La notificación de prueba debe llegar al celular.

3. Haga el primer completo a mano y verifique:

   ```
   $ sudo /opt/veta/deploy/scripts/backup.sh full
   ```

   La salida termina en `==> backup full OK: <ETIQUETA>`. El script falla si
   `pgbackrest verify` no informa `status: ok`.

4. Revise el estado en cualquier momento:

   ```
   $ cd /opt/veta/deploy && sudo docker compose exec db pgbackrest --stanza=veta info
   $ journalctl -u veta-backup.service -u veta-backup-check.service --since -2d
   ```

`backup-check.sh` falla en estos casos:
- falla `pgbackrest check`;
- el último respaldo terminado tiene más de 36 h. El límite se cambia con
  `VETA_BACKUP_MAX_AGE_HOURS` en `deploy/.env` (o en el entorno, que tiene
  prioridad);
- el archivado de WAL está fallando ahora mismo
  (`last_failed_time > last_archived_time` en `pg_stat_archiver`);
- `failed_count` creció desde el chequeo anterior.

## 8. `vzdump` de la VM a pbs03, en el namespace `veta`

Los respaldos de Veta van a un **namespace propio, `veta`**, en el datastore
de pbs03, a través de un almacenamiento de PVE dedicado: `pbs03-veta.sp`.
Así la retención, la verificación, el cifrado y el *sync* de Veta no tocan
los respaldos de las demás VMs, que siguen en `pbs03.sp`.

1. **Revise primero lo que ya existe.** No duplique trabajos.

   ```
   # cat /etc/pve/jobs.cfg
   # grep -nE '^\s+(all|pool|exclude|vmid|storage) ' /etc/pve/jobs.cfg
   # grep -A8 '^pbs:' /etc/pve/storage.cfg
   # pvesm status | grep -E 'pbs0[13]'
   ```

   - Un trabajo con `all 1` (todas las VMs) o con `pool <nombre>` (si la VM
     de Veta entra en ese pool) también respaldaría a Veta. Sumado al
     trabajo de abajo, serían respaldos dobles, y el segundo iría con otra
     retención. Excluya a Veta de ese trabajo y **conserve la lista
     existente**: `exclude` reemplaza la lista completa.

     ```
     # pvesh get /cluster/backup/<ID_EXISTENTE> --output-format json | grep -o '"exclude":"[^"]*"'
     # pvesh set /cluster/backup/<ID_EXISTENTE> --exclude <EXCLUIDAS_ACTUALES>,<VMID>   # (verificar)
     ```

   - `pbs01.sp` y `pbs03.sp` muestran el mismo espacio usado (~1,57 TB). Puede
     ser que ya exista un *sync* entre ellos, o que las dos entradas apunten
     al mismo servidor o datastore. En `storage.cfg`, compare `server` y
     `datastore`. Si son iguales, aclárelo antes de seguir: la copia "fuera
     del sitio" no existiría.

2. **Cree el namespace `veta` en pbs03.** En la interfaz de pbs03, vaya a
   *Datastore → <DATASTORE_PBS03> → Content* y agregue el namespace `veta`
   (botón de namespace). También se puede desde el nodo PVE:

   ```
   # proxmox-backup-client namespace create veta --repository '<USUARIO_PBS03>@<IP_PBS03>:<DATASTORE_PBS03>'   # (verificar)
   ```

   El usuario que usa PVE necesita al menos `DatastoreBackup` sobre
   `/datastore/<DATASTORE_PBS03>/veta`. Si ya lo tiene sobre
   `/datastore/<DATASTORE_PBS03>` con propagación, no hace falta nada más.

3. **Cree el almacenamiento `pbs03-veta.sp`** con los mismos datos de
   conexión de `pbs03.sp` (servidor, datastore, usuario y huella, de
   `grep -A8 '^pbs: pbs03.sp' /etc/pve/storage.cfg`) más el namespace. La
   retención de PVE queda en `keep-all=1` **solo** para este almacenamiento,
   porque la retención la maneja PBS (paso 6).

   ```
   # pvesm add pbs pbs03-veta.sp --server <IP_PBS03> --datastore <DATASTORE_PBS03> \
       --namespace veta --username <USUARIO_PBS03> --fingerprint '<HUELLA_PBS03>' \
       --password "$(cat /etc/pve/priv/storage/pbs03.sp.pw)" \
       --content backup --prune-backups keep-all=1
   # pvesm status --storage pbs03-veta.sp
   ```

   **Por qué la retención va en PBS (PBS 4.x).** Se puede poner en PVE
   (`prune-backups`), pero aquí la maneja un *prune job* de pbs03 limitado
   al namespace `veta`. Así:
   - hay una sola política;
   - no depende del nodo;
   - el usuario de PVE no necesita `Datastore.Prune`, y un nodo comprometido
     no puede borrar respaldos.

4. **Cifrado del lado del cliente (recomendado, antes del primer
   respaldo).** pbs03 y pbs01 están en otras sedes. Con cifrado, quien tenga
   acceso a esos servidores no puede leer la base de datos.

   > **Advertencia: sin la clave, los respaldos no se pueden recuperar.**
   > Perder la clave equivale a perder todos los respaldos cifrados. Nadie
   > puede recuperarlos, tampoco Proxmox. Además, al borrar el almacenamiento
   > `pbs03-veta.sp` de PVE se borra su archivo de clave.
   >
   > La clave es **por almacenamiento**. Por eso se pone en `pbs03-veta.sp` y
   > no en `pbs03.sp`: solo se cifran los respaldos de Veta.

   ```
   # pvesm set pbs03-veta.sp --encryption-key autogen
   # ls -l /etc/pve/priv/storage/pbs03-veta.sp.enc
   # proxmox-backup-client key paperkey /etc/pve/priv/storage/pbs03-veta.sp.enc --output-format text > /root/pbs03-veta-paperkey.txt
   ```

   **Custodia de la clave (obligatoria, el mismo día):**
   - Copie el contenido de `/etc/pve/priv/storage/pbs03-veta.sp.enc` al
     gestor de contraseñas de la empresa.
   - Imprima `pbs03-veta-paperkey.txt` (QR + texto), guárdelo en un sobre
     cerrado en la caja fuerte de una sede distinta a la del nodo y borre el
     archivo: `shred -u /root/pbs03-veta-paperkey.txt`.
   - **Nunca** deje la clave solo en el nodo: si el nodo se pierde, la clave
     se pierde con él.
   - Para restaurar desde pbs01, el PVE que restaura necesita un
     almacenamiento hacia el namespace `veta` de pbs01 con la misma clave:
     `pvesm add pbs pbs01-veta.sp … --namespace veta --encryption-key <archivo.enc>`.

5. **Cree el trabajo diario** a las 03:00, en modo `snapshot`, hacia
   `pbs03-veta.sp`:

   ```
   # pvesh create /cluster/backup --id veta-pbs03 \
       --vmid <VMID> --storage pbs03-veta.sp --mode snapshot \
       --schedule '03:00' --enabled 1 --repeat-missed 1 \
       --prune-backups keep-all=1 \
       --fleecing enabled=1,storage=zfs01.sp \
       --notification-mode notification-system \
       --notes-template '{{guestname}} {{vmid}}' \
       --comment 'Veta: diario 03:00 a pbs03/ns veta (retención en PBS)'
   # cat /etc/pve/jobs.cfg
   ```

   - `fleecing` guarda en el nodo los bloques que la VM escribe durante el
     respaldo. Sin esa opción, como pbs03 está en otra sede y se llega por
     VPN, la VM escribiría a la velocidad del enlace mientras dura el
     `vzdump`.
   - En modo `snapshot`, el agente QEMU congela los sistemas de archivos un
     instante, y PostgreSQL arranca de esa copia como después de un corte de
     luz. Lo consistente para la base de datos es el repositorio de
     pgBackRest que viaja dentro de la VM.

   **Primer respaldo:** es completo y cruza la VPN entre sedes. Lance el
   primero fuera de horario (por ejemplo un viernes en la noche) y
   obsérvelo:

   ```
   # vzdump <VMID> --storage pbs03-veta.sp --mode snapshot --fleecing enabled=1,storage=zfs01.sp
   ```

   Los siguientes son incrementales: el *dirty bitmap* de QEMU envía solo los
   bloques cambiados mientras la VM no se apague.

6. **En pbs03** (como root): verificación posterior y retención del
   namespace `veta`.

   > **Antes de ejecutar:** `verify-new` es una opción de **todo el
   > datastore**. Desde ese momento, PBS verifica cada respaldo nuevo de
   > todas las VMs, lo que suma lectura de disco en pbs03. Si eso no es
   > aceptable, omita esa línea y confíe en el *verify job* diario, que sí
   > se limita a `--ns veta`. El *prune job* y el *verify job* van con
   > `--ns veta`. Sin ese parámetro, aplicarían a **todo** el datastore y
   > borrarían respaldos de otras VMs según la retención de Veta.

   ```
   # proxmox-backup-manager prune-job list
   # proxmox-backup-manager verify-job list
   # proxmox-backup-manager datastore update <DATASTORE_PBS03> --verify-new true
   # proxmox-backup-manager prune-job create veta-retencion --store <DATASTORE_PBS03> \
       --ns veta --max-depth 0 \
       --schedule '05:00' --keep-daily 7 --keep-weekly 4 --keep-monthly 6
   # proxmox-backup-manager verify-job create veta-verify --store <DATASTORE_PBS03> \
       --ns veta --schedule '04:30' --ignore-verified true --outdated-after 30
   # proxmox-backup-manager prune-job list
   ```

   - `verify-new true` verifica cada respaldo apenas termina. Es la
     "verificación posterior".
   - El *verify job* vuelve a verificar cada 30 días.
   - La recolección de basura (GC) es del datastore completo. Si no tiene
     horario, prográmela después del *prune*:
     `proxmox-backup-manager datastore update <DATASTORE_PBS03> --gc-schedule '05:30'`.

7. **Notificaciones de PVE y PBS (obligatorio, y pruébelas).** Un respaldo
   que falla sin que nadie se entere no sirve.
   - **PVE** (*Datacenter → Notifications*):
     1. Cree un destino (*target*): SMTP, Gotify o Webhook. El webhook puede
        apuntar al mismo ntfy de `VETA_ALERT_WEBHOOK`.
     2. Use el botón **Test** del destino y confirme que la prueba llega.
     3. Cree un *matcher* con `match-field exact:type=vzdump` y severidad
        `error` y `warning` hacia ese destino.
     4. El trabajo del paso 5 ya usa `--notification-mode notification-system`.
        Los datos de los destinos quedan en `/etc/pve/notifications.cfg` y
        `/etc/pve/priv/notifications.cfg`.
   - **PBS** (en pbs03 y en pbs01, *Configuration → Notifications*):
     1. Cree un destino igual que en PVE y pruébelo con **Test**.
     2. Cree un *matcher* con `match-field exact:type=verification,prune,sync,gc`
        y severidad `error`.
     3. Confirme que cada datastore usa el sistema nuevo (en la CLI, los
        datastores creados por línea de comandos quedan en `legacy-sendmail`):

        ```
        # proxmox-backup-manager datastore update <DATASTORE> --notification-mode notification-system   # (verificar)
        ```

   - **Prueba real** (una vez): ejecute a mano el *verify job*
     (`proxmox-backup-manager verify-job run veta-verify`, verificar) y
     el trabajo de PVE (*Datacenter → Backup → Run now*). Confirme que llega
     la notificación de éxito. Para probar una falla, apague pbs03 en una
     ventana de mantenimiento o use una huella errónea en una copia de
     prueba del almacenamiento.

8. Verificación, al día siguiente:

   ```
   # pvesm list pbs03-veta.sp --vmid <VMID>
   ```

   En la interfaz de pbs03 (*Datastore → Content → namespace `veta`*), el
   respaldo debe aparecer con el estado de verificación en verde y el
   candado de cifrado.

## 9. Copia fuera del sitio: pbs01 trae el namespace `veta` de pbs03

El *sync job* se crea **en pbs01** (modo *pull*) y corre **después** de la
ventana de verificación de pbs03: `vzdump` 03:00 → `verify-new` → *verify
job* 04:30 → *prune* 05:00 → GC 05:30 → *sync* 06:30.

1. Revise si ya existe (vea la observación del paso 8.1):

   ```
   # proxmox-backup-manager remote list
   # proxmox-backup-manager sync-job list
   # cat /etc/proxmox-backup/sync.cfg
   ```

   Un *sync* existente de todo el datastore de pbs03 (`remote-ns` raíz, sin
   `max-depth`) ya recorre los namespaces y copia `veta` a un namespace del
   mismo nombre en pbs01. Si es así, no cree otro. Solo confirme el
   horario, que `remove-vanished` sea `false`, y siga en el punto 4.

2. **En pbs03**, cree una identidad de solo lectura para el *sync*. Use un
   token de API, no la contraseña de un usuario. Limite el permiso al
   namespace `veta`:

   ```
   # proxmox-backup-manager user create sync@pbs --comment 'sync desde pbs01'   # (verificar) si no existe
   # proxmox-backup-manager user generate-token sync@pbs pbs01
   # proxmox-backup-manager acl update /datastore/<DATASTORE_PBS03>/veta DatastoreReader --auth-id 'sync@pbs!pbs01'
   # proxmox-backup-manager cert info | grep Fingerprint
   ```

   `generate-token` muestra el secreto **una sola vez**. Guárdelo en el
   gestor de contraseñas.

3. **En pbs01**, cree el namespace `veta` en su datastore (como en el paso
   8.2), el *remote* y el *sync* limitado a ese namespace. Lo más seguro es
   hacerlo en la interfaz (*Configuration → Remotes* y *Datastore → Sync
   Jobs*), para que el secreto no quede en el historial de la shell. Por
   CLI, deje un espacio al inicio de la línea y use `HISTCONTROL=ignorespace`:

   ```
   #  proxmox-backup-manager remote create pbs03 --host <IP_PBS03> \
       --auth-id 'sync@pbs!pbs01' --password '<SECRETO_DEL_TOKEN>' --fingerprint '<HUELLA_PBS03>'
   # proxmox-backup-manager sync-job create pbs03-veta-a-pbs01 \
       --remote pbs03 --remote-store <DATASTORE_PBS03> --remote-ns veta \
       --store <DATASTORE_PBS01> --ns veta --max-depth 0 \
       --schedule '06:30' --remove-vanished false \
       --rate-in 20MiB
   ```

   - `--auth-id` es el nombre del campo en PBS 2.x a 4.x. La documentación
     antigua muestra `--userid`.
   - `--rate-in` evita saturar la VPN durante el día mientras corre el
     primer *sync*, que es completo. Ajústelo al enlace.

4. Dé a pbs01 su propia retención para el namespace `veta`, igual o más
   larga, y su verificación. Con `remove-vanished false`, lo que se borra en
   pbs03 no se borra en pbs01:

   ```
   # proxmox-backup-manager prune-job create veta-retencion --store <DATASTORE_PBS01> \
       --ns veta --max-depth 0 --schedule '08:00' --keep-daily 7 --keep-weekly 4 --keep-monthly 12
   # proxmox-backup-manager verify-job create veta-verify --store <DATASTORE_PBS01> \
       --ns veta --schedule 'sun 09:00' --ignore-verified true --outdated-after 30
   ```

   Configure las notificaciones de pbs01 como en el paso 8.7.

5. Verificación, al día siguiente, en pbs01:

   ```
   # proxmox-backup-manager sync-job list
   # proxmox-backup-manager task list --limit 20 | grep -i sync   # (verificar)
   ```

   En la interfaz de pbs01 (*Datastore → Content → namespace `veta`*) debe
   aparecer el grupo `vm/<VMID>` con la fecha del día.

## 10. Prueba de restauración trimestral

Hágala el primero de enero, abril, julio y octubre, y después de cada
actualización mayor:

1. **En la VM, restaure PostgreSQL a un contenedor desechable.** La prueba
   no toca el volumen de producción, monta el repositorio en solo lectura y
   corre sin red. Antes de empezar, revisa que haya espacio libre.

   ```
   $ sudo /opt/veta/deploy/scripts/restore-test.sh
   $ sudo /opt/veta/deploy/scripts/restore-test.sh --target "$(date -u -d '-1 day' '+%F %T')+00"
   ```

   Cada ejecución debe terminar en `RESTORE OK`.

2. **En el nodo, restaure la VM desde pbs03 a un VMID nuevo**, con la red
   desconectada para no duplicar la IP, y compruebe que arranca. Use la
   variante de prueba del paso 11.1.
3. **Registre el resultado en el acta de TI:** fecha, respaldo usado,
   duración, `RESTORE OK` (sí/no), quién la hizo e incidencias.

---

## 11. Restauración completa

> **Antes de cualquier restauración destructiva:**
> 1. Tome un respaldo del estado actual, aunque esté dañado, para poder
>    volver atrás. Márquelo como protegido para que ningún *prune* lo borre:
>    `# vzdump <VMID> --storage pbs03-veta.sp --mode snapshot --protected 1 --notes-template 'antes de restaurar'`.
>    Cuando ya no lo necesite, quite la protección desde la interfaz de pbs03.
> 2. Anote el respaldo que va a restaurar y la hora objetivo.
> 3. Avise a los usuarios y detenga el uso de Veta.

### 11.1 Restaurar la VM desde PBS (`qmrestore`)

1. Liste los respaldos:

   ```
   # pvesm list pbs03-veta.sp --vmid <VMID>
   ```

   Si pbs03 no está disponible, use el almacenamiento hacia el namespace
   `veta` de pbs01 (`pbs01-veta.sp`, paso 8.4).

2. **Variante de prueba (no destructiva).** Restaure a un VMID nuevo sin
   red:

   ```
   # qmrestore pbs03-veta.sp:backup/vm/<VMID>/<FECHA_ISO> <VMID_PRUEBA> --storage zfs01.sp --unique 1
   # qm set <VMID_PRUEBA> --net0 virtio,bridge=vmbr0,firewall=1,link_down=1 --onboot 0
   # qm start <VMID_PRUEBA>
   ```

   Revise el arranque por la consola. Después ejecute `qm stop <VMID_PRUEBA>`
   y `qm destroy <VMID_PRUEBA>`.

3. **Variante de reemplazo (destructiva: sobrescribe la VM actual).**

   ```
   # qm shutdown <VMID> --timeout 120 || qm stop <VMID>
   # qmrestore pbs03-veta.sp:backup/vm/<VMID>/<FECHA_ISO> <VMID> --storage zfs01.sp --force 1
   # qm start <VMID>
   ```

   **(verificar)** La documentación de pve-docs, en la sección *Restore Over
   an Existing Guest* de `vzdump`, describe la "identidad de guest" de PVE
   9.3. `qmrestore` rechaza un respaldo cuyo `uid` no coincide con el de la
   VM existente, por ejemplo cuando se reutilizó un VMID, salvo que se use
   `--allow-identity-mismatch 1`. Confirme con `qmrestore --help` que la
   opción existe en el nodo. Úsela solo si está seguro de que es la VM
   correcta.

   Con `--live-restore 1`, la VM arranca mientras se restaura. Sirve si el
   enlace con el PBS es lento, pero si la restauración falla a mitad de
   camino, la VM queda inutilizable.

4. **Verificación:** `curl -k https://veta.supellex.lan/healthz` responde
   `{"status":"ok"}`. Luego corra `restore-test.sh`.

**Rollback:** restaure con `qmrestore` el respaldo protegido "antes de
restaurar" del recuadro inicial.

**Desastre en la sede del nodo:**
1. En otro PVE, agregue `pbs01-veta.sp` (namespace `veta`, con la clave de
   cifrado del paso 8.4) y restaure desde ahí con el mismo `qmrestore`.
2. Revise `cpu`, `vmbr0` y las IP de la nueva red.
3. Actualice `VETA_BIND_IP_LAN` y `VETA_BIND_IP_TS` en `.env`, y el DNS.

### 11.2 Restaurar PostgreSQL a un punto en el tiempo (pgBackRest)

Use esta restauración cuando la VM está sana pero los datos no, por ejemplo
tras un borrado o una actualización con errores. El procedimiento se probó
de punta a punta con el stack de este repositorio, incluido el reintento con
`--target-timeline=current`.

> **Destructivo:** sobrescribe el volumen `pgdata` de producción. Antes,
> haga el `vzdump` protegido del recuadro inicial y ensaye la misma hora
> objetivo con `restore-test.sh --target`, que no toca producción.

```
$ cd /opt/veta/deploy
$ sudo ./scripts/restore-test.sh --target "2026-12-19 14:30:00-05"          # ensayo: debe dar RESTORE OK
$ sudo docker compose exec db pgbackrest --stanza=veta info                    # respaldos disponibles
$ sudo docker compose stop caddy veta db
$ sudo docker compose run --rm --no-deps db \
    pgbackrest --stanza=veta --delta --type=time "--target=2026-12-19 14:30:00-05" \
    --target-action=promote restore
$ sudo ./scripts/up.sh
$ sudo docker compose logs db | tail -20            # "waiting for recovery to finish" y luego listo
$ sudo ./scripts/backup.sh full                     # nueva línea de tiempo: respaldo completo inmediato
```

- **Volver a un respaldo concreto** en lugar de una hora: use
  `--set=<ETIQUETA> --type=immediate --target-action=promote`. Por ejemplo,
  la etiqueta previa a una actualización que imprime `upgrade.sh`.
- **Arranque de `db`:** la entrada del contenedor espera a que termine la
  recuperación y ascienda la base antes de aceptar conexiones. `migrate`
  vuelve a correr y no hace nada si el esquema ya está al día. Si la
  recuperación dura más que la ventana del *healthcheck*, vuelva a ejecutar
  `up.sh` cuando termine.

**Rollback o reintento con otra hora.** Al ascender, la restauración crea una
**nueva línea de tiempo** (por ejemplo la 2), y esa línea se archiva en el
repositorio. Por defecto, una segunda restauración sigue la línea **más
reciente**. Si el objetivo nuevo es posterior al punto donde se ramificó la
primera restauración, el resultado no incluiría los cambios que sí existían
en la línea original. Lo comprobamos así: con una restauración previa a T1, un
reintento a T2 devolvió los datos de T1.

Para reintentar sobre la línea original (la del respaldo), agregue
`--target-timeline=current` al ensayo y a la restauración:

```
$ sudo ./scripts/restore-test.sh --target "2026-12-19 14:45:00-05" --target-timeline current
$ sudo docker compose stop caddy veta db
$ sudo docker compose run --rm --no-deps db \
    pgbackrest --stanza=veta --delta --type=time "--target=2026-12-19 14:45:00-05" \
    --target-timeline=current --target-action=promote restore
$ sudo ./scripts/up.sh
```

Si no está seguro de en qué línea están los datos que busca, restaure primero
el `vzdump` protegido del recuadro inicial (11.1). Así vuelve al estado
exacto previo a la primera restauración. Si el repositorio también está
dañado, use ese mismo `vzdump`.

## 12. Actualizar Veta

```
$ cd /opt/veta && sudo git fetch --tags && sudo git checkout <vNUEVA>
$ sudo /opt/veta/deploy/scripts/upgrade.sh <vNUEVA>
```

`upgrade.sh` hace esto:

1. **Comprueba que la imagen actual exista**, `<VETA_IMAGE>:<versión actual>`.
   Es la imagen a la que se vuelve si algo falla. Si no existe, se detiene
   sin cambiar nada.
2. **Construye** la imagen nueva desde el código ya actualizado con
   `git checkout`, con la etiqueta `<vNUEVA>`. Con `--pull`, la descarga del
   registro; con `--local`, usa una imagen ya cargada (`docker load`). En
   ningún caso toca la imagen anterior.
3. **Hace `backup.sh full`** e imprime la etiqueta del respaldo.
4. **Cambia la versión en `.env`** (la anterior queda en
   `deploy/.previous-version`) y ejecuta `migrate up`, `up -d` y los health
   checks.

Si algo falla o se interrumpe (Ctrl-C) después de cambiar `.env`, el
script hace lo siguiente:
- vuelve a poner en `.env` la versión de `.previous-version`;
- levanta esa imagen;
- imprime la etiqueta del respaldo previo y sale con error.

Las migraciones **no** se deshacen con `down`. Si la versión anterior no
funciona con el esquema nuevo, restaure ese respaldo como en 11.2
(`--set=<ETIQUETA> --type=immediate`).

`veta migrate up` es seguro aunque dos procesos lo ejecuten a la vez: un
*advisory lock* de PostgreSQL los serializa.

## 13. Actualizaciones de seguridad de la imagen `db`

`unattended-upgrades` actualiza la VM, pero no el contenido de las imágenes.
Una vez al mes, y cuando Ubuntu publique un aviso de seguridad de PostgreSQL
o de OpenSSL, reconstruya la imagen `db` desde una base Ubuntu actualizada:

```
$ cd /opt/veta/deploy
$ sudo ./scripts/backup.sh full                                  # respaldo previo
$ sudo docker compose build --pull --no-cache db
$ sudo docker compose run --rm --no-deps --entrypoint postgres db --version   # versión nueva
$ sudo ./scripts/up.sh                                           # recrea db con la imagen nueva
$ sudo ./scripts/backup-check.sh
```

Se reinicia solo el contenedor `db`, y Veta pierde la conexión unos
segundos. Si Ubuntu cambiara la versión mayor de PostgreSQL, no se
actualiza así: se necesita `pg_upgrade` o un volcado y una restauración.
Esta imagen fija `postgresql-18`, así que la reconstrucción no cambia de
versión mayor.

Para la imagen de Veta (Go en `distroless`), reconstruya con la próxima
versión, mediante `upgrade.sh`.

---

## 14. Volumen de archivos (`veta-files`)

Las imágenes de productos se guardan por contenido (nombre = SHA-256) en el
volumen Docker `veta-files`, montado en `/var/lib/veta/files` del contenedor
`veta` (`VETA_FILES_DIR`, valor por defecto). Solo se aceptan JPEG, PNG y
WebP de hasta 10 MiB, detectados por contenido.

- **Respaldo:** el volumen vive en el disco de la VM, así que lo cubre el
  `vzdump` del paso 8 (y su copia en pbs01). **pgBackRest no lo cubre**: una
  restauración solo de PostgreSQL (11.2) deja los archivos como estaban. Como
  los archivos nunca se modifican ni se borran al quitar una imagen del
  catálogo, una base restaurada a una hora anterior sigue encontrando sus
  imágenes.
- **Espacio:** `sudo docker system df -v | grep veta-files`. El catálogo
  importado de Shopify ocupa del orden de cientos de MB (verificar tras la
  importación).
- **Comprobación rápida** desde el host (la imagen de Veta es *distroless*,
  sin shell; el proyecto de compose se llama `veta`):

  ```
  $ sudo docker volume inspect veta_veta-files --format '{{ .Mountpoint }}'
  $ sudo ls /var/lib/docker/volumes/veta_veta-files/_data | head
  ```

## 15. Importación del catálogo de Shopify

La importación se hace **una vez** (y se puede repetir sin duplicar: la clave
es el `shopify_id` de cada producto, y cada producto entra en su propia
transacción). El contenedor `veta` no sale a internet: la VM descarga una
instantánea y el contenedor la lee de un directorio montado.

1. **Descargar la instantánea en la VM** (necesita `curl`, `jq` y
   `sha256sum`):

   ```
   $ sudo apt-get install -y curl jq coreutils
   $ sudo mkdir -p /srv/shopify && sudo chown "$USER" /srv/shopify
   $ /opt/veta/deploy/scripts/shopify-snapshot.sh /srv/shopify
   $ jq '{products, variants, images}' /srv/shopify/manifest.json
   ```

   El script falla si la tienda lista menos de 121 productos (use
   `--allow-fewer` solo si sabe por qué hay menos). Repetirlo solo descarga
   lo que cambió.

2. **Simulación (`--dry-run`)**: valida y muestra el reporte sin guardar nada.

   ```
   $ cd /opt/veta/deploy
   $ sudo docker compose run --rm --no-deps -T -v /srv/shopify:/snapshot:ro \
       veta import shopify --dir /snapshot --dry-run | tee /srv/shopify/dry-run.txt
   ```

   La salida empieza con `simulación (--dry-run): no se guardó nada` y el
   número de productos de la instantánea; luego, creados, actualizados, sin
   cambios, imágenes, SKU, advertencias y errores.

3. **Importación real** (mismo comando sin `--dry-run`):

   ```
   $ sudo docker compose run --rm --no-deps -T -v /srv/shopify:/snapshot:ro \
       veta import shopify --dir /snapshot | tee /srv/shopify/import.txt
   ```

4. **Revisar el reporte.** Esperado: 121 productos y 195 variantes, cero
   errores. Cada advertencia nombra el producto: revíselas en *Catálogo*.
   Si un producto falla, los demás quedan importados; corrija la causa y
   vuelva a correr el paso 3 (los ya importados salen como "sin cambios").

5. **Reclasificar `item_type`.** Todo entra como `bajo_pedido` con 30 días
   de entrega (decisión D1). En *Catálogo e inventario → Catálogo*, filtre por
   categoría y cambie a `stock` los productos que se tienen en bodega, e
   `insumo` los materiales. Solo `stock` e `insumo` llevan existencias.

6. **Cargar saldos iniciales** en *Catálogo e inventario → Saldos
   iniciales*: un CSV con el encabezado `sku,bodega,cantidad,costo_unitario`
   (por ejemplo `SX-SOF-0007-02,BAQ-PPAL,3,1250000`). La pantalla primero
   **revisa** el archivo y muestra los errores por línea; solo un archivo sin
   errores se puede confirmar, y se aplica todo o nada.

**Rollback:** la importación no tiene "deshacer". Antes del paso 3 haga
`sudo /opt/veta/deploy/scripts/backup.sh full` y anote la etiqueta; para
volver, restaure esa etiqueta como en 11.2.

## 16. `veta-public`: la API pública del catálogo

`veta-public` sirve a la página web el catálogo **publicado** (sin costos,
saldos por bodega, terceros ni usuarios). Corre en **su propia VM o LXC**,
expuesta a internet, y llega al ERP solo por Tailscale. El ERP nunca se
publica.

```mermaid
flowchart LR
  web[Navegador / sitio web] -- HTTPS 443 --> caddy[Caddy público<br/>ACME]
  caddy --> pub[veta-public]
  pub -- Tailscale, HTTPS 443<br/>token catalog:read --> erp[Caddy del ERP<br/>veta.supellex.lan]
  erp --> veta[Veta]
```

1. **Host:** VM o LXC Ubuntu LTS no privilegiado, 1 vCPU, 1 GB de RAM y
   10 GB de disco bastan (verificar con el tráfico real). Instale Docker y
   Tailscale como en el paso 4. En la consola de Tailscale, dele una
   etiqueta propia (por ejemplo `tag:veta-public`) y una ACL que **solo** le
   permita `veta.supellex.lan:443` (la IP de Tailscale del ERP).
2. **Raíz de la CA del ERP:** copie el `root.crt` de Caddy del ERP (sección
   *Certificado raíz de Caddy*) a `deploy/public/erp-ca.crt` en el host de
   `veta-public` y compare la huella SHA-256. Ese archivo está en
   `.gitignore`.
3. **Token:** en Veta, *Sistema → Integraciones → Emitir token*, con nombre
   `veta-public`. El texto se muestra **una sola vez**: guárdelo en el
   gestor de contraseñas. Alternativa por CLI en la VM del ERP (imprime solo
   el token por la salida estándar):

   ```
   $ cd /opt/veta/deploy
   $ sudo docker compose run --rm --no-deps -T veta admin issue-token --name veta-public --scope catalog:read
   ```

4. **Configurar y levantar:**

   ```
   $ git clone https://github.com/F3rn4ndo09/Veta.git /opt/veta && cd /opt/veta && git checkout v0.2.0
   $ cd deploy/public && cp .env.example .env && chmod 600 .env
   $ $EDITOR .env    # VETA_PUBLIC_HOSTNAME, ACME_EMAIL, UPSTREAM_IP (tailscale ip -4 del ERP), TOKEN, ALLOWED_ORIGINS
   $ sudo docker compose up -d --build
   $ sudo docker compose ps     # veta-public y caddy "healthy"
   ```

5. **DNS público:** registro A (y AAAA si aplica) de `VETA_PUBLIC_HOSTNAME`
   a la IP pública. **Router:** reenvíe **solo** TCP 80 y 443 a este host
   (80 lo usa ACME). Ningún otro puerto, y nunca hacia la VM del ERP.
6. **Verificar desde fuera de la red** (datos móviles, por ejemplo):

   ```
   $ curl -s https://<VETA_PUBLIC_HOSTNAME>/v1/products | jq length
   $ curl -sI https://<VETA_PUBLIC_HOSTNAME>/v1/products | grep -i etag
   ```

   El número coincide con los productos publicados y activos. Un producto
   que se despublica desaparece en la siguiente sincronización (cada minuto).

**Rollback:** `sudo docker compose down` en el host de `veta-public` y quitar
el reenvío de puertos del router; revocar el token en *Integraciones*. El
ERP no cambia.

## 17. Rotación de tokens de servicio

Rote el token de `veta-public` al menos una vez al año, si alguien que lo
conoció deja la empresa o si sospecha que se filtró.

1. Emita un token nuevo (*Integraciones* o `veta admin issue-token`).
2. En el host de `veta-public`, cambie `VETA_PUBLIC_TOKEN` en `.env` y
   ejecute `sudo docker compose up -d` (recrea el contenedor).
3. Compruebe que sincroniza: `sudo docker compose logs --since 5m veta-public`
   sin errores 401, y `curl` del paso 16.6.
4. Revoque el token anterior en *Integraciones* (pide confirmación). El
   "Último uso" del token viejo deja de avanzar.

Mientras los pasos 2 y 3 no terminen, `veta-public` sigue sirviendo su copia
en memoria y en disco (se marca como vieja a los 15 minutos), así que la web
no se cae durante la rotación.

## Certificado raíz de Caddy (`tls internal`)

Caddy firma el certificado de `veta.supellex.lan` con su propia CA. La raíz
dura 10 años y se guarda en el volumen `caddy-data`, que va dentro del
`vzdump`. Si ese volumen se pierde, Caddy crea otra raíz y hay que volver a
instalarla en todos los equipos.

1. Exporte la raíz y anote su huella:

   ```
   $ cd /opt/veta/deploy
   $ sudo docker compose cp caddy:/data/caddy/pki/authorities/local/root.crt ./veta-root-ca.crt
   $ openssl x509 -in veta-root-ca.crt -noout -subject -enddate -fingerprint -sha256
   ```

   Distribuya **solo** `root.crt`, nunca `root.key`. En cada equipo, compare
   la huella SHA-256 antes de confiar en el certificado.

2. Instálela según el sistema:
   - **Windows** (PowerShell como administrador):
     `certutil -addstore -f Root veta-root-ca.crt`. Si hay dominio, distribúyala
     por GPO (*Directivas de clave pública → Entidades de certificación raíz de
     confianza*). Chrome y Edge usan el almacén de Windows.
   - **macOS:**
     `sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain veta-root-ca.crt`.
   - **iOS / iPadOS:**
     1. Envíe el `.crt` por AirDrop o correo y ábralo.
     2. Vaya a *Ajustes → General → VPN y gestión de dispositivos* e instale el
        perfil.
     3. Vaya a *Ajustes → General → Información → Ajustes de confianza de
        certificados* y active la confianza total para la raíz.
   - **Android:** *Ajustes → Seguridad → Más ajustes de seguridad → Cifrado y
     credenciales → Instalar un certificado → Certificado de CA*. La ruta
     cambia según el fabricante. Chrome lo acepta. Firefox para Android usa su
     propio almacén: active *Ajustes → Acerca de Firefox → (toques en el logo)
     → Usar certificados de terceros* (verificar).
   - **Firefox de escritorio:** *Ajustes → Privacidad y seguridad → Ver
     certificados → Autoridades → Importar*, o la directiva
     `security.enterprise_roots.enabled`.

3. Verificación: en el navegador, `https://veta.supellex.lan` abre sin aviso
   y el certificado lo emite *Caddy Local Authority*.

## Solución de problemas

| Síntoma | Diagnóstico | Solución |
|---|---|---|
| `up.sh` dice `VETA_BIND_IP_TS is not set`, `placeholders left` o `has mode` | `.env` incompleto o con permisos abiertos | complete los valores; `sudo chmod 600 deploy/.env` |
| Caddy no arranca: `cannot assign requested address` | la IP de Tailscale no existía cuando subió Docker | revise el sysctl del paso 4.3; `sudo deploy/scripts/up.sh` |
| `migrate` termina con error y `veta` no arranca | `sudo docker compose logs migrate` | corrija la causa; `sudo deploy/scripts/up.sh` vuelve a correr `migrate` |
| `migrate` espera "failed to acquire lock" | otro `migrate up` tiene el *advisory lock* | espere (reintenta hasta 5 min); revise `SELECT * FROM pg_locks WHERE locktype='advisory'` |
| `backup.sh` falla en `verify` | `sudo docker compose exec db pgbackrest --stanza=veta verify --output=text --verbose` | revise los archivos marcados; haga un `full` nuevo |
| `archive-push` falla (WAL se acumula en `pgdata/pg_wal`) | `sudo docker compose exec db pgbackrest --stanza=veta check` | revise espacio (`df -h`) y el log de `db`; mientras el archivado falle, PostgreSQL no borra los WAL |
| El audit_log muestra la IP de Caddy | `VETA_TRUSTED_PROXIES` no coincide con `VETA_CADDY_IP` | deje los dos valores por defecto o cámbielos juntos |
| Navegador: "conexión no privada" | raíz de Caddy no instalada o nombre distinto de `VETA_HOSTNAME` | instale la raíz; entre siempre por `veta.supellex.lan` |
| Peticiones rechazadas con 403 desde el navegador | el `Origin` no coincide con `VETA_BASE_URL` | use el nombre de `VETA_HOSTNAME`, no la IP |
| `zfs01.sp` por encima del 80 % | `zpool list zfs01.sp` | libere espacio o mueva el disco: `qm disk move <VMID> scsi0 freespace.sp --format qcow2 --delete 1` (verificar) |
| Llega una alerta `veta-backup…FAILED` | `journalctl -u veta-backup.service -u veta-backup-check.service -n 50` | corrija la causa y ejecute `sudo systemctl start veta-backup.service` o `veta-backup-check.service` hasta que pase |
| `upgrade.sh` dice `rollback image … is not present locally` | la imagen de la versión actual se borró (`docker image prune`) | reconstrúyala: `git checkout <versión actual> && sudo docker compose build veta`, luego vuelva a la nueva |
| `restore-test.sh` dice `not enough free space` | el disco de Docker no tiene espacio para la copia de prueba | libere espacio (`docker system df`) o amplíe el disco |
| `veta import shopify` dice `no such file` | el directorio no está montado en el contenedor | use `-v /srv/shopify:/snapshot:ro` y `--dir /snapshot` |
| `veta-public` responde datos viejos | `sudo docker compose logs veta-public` (en su host): 401 = token revocado, error TLS = `erp-ca.crt` equivocado, timeout = ACL de Tailscale | corrija y `sudo docker compose up -d` |
| El `vzdump` tarda horas | primer respaldo completo por la VPN | normal la primera vez; luego es incremental. Si la VM se apaga, el *dirty bitmap* se pierde y el siguiente vuelve a leer todo el disco (solo envía lo que cambió) |

## Rollback (resumen)

| Cambio | Cómo volver |
|---|---|
| Importación de Shopify (15) | restaurar el respaldo `full` previo como en 11.2 (`--set=<ETIQUETA>`) |
| `veta-public` (16) | `docker compose down` en su host, quitar el reenvío 80/443 y revocar el token |
| Firewall (paso 3) | `enable: 0` en `cluster.fw` / `<VMID>.fw`, o restaurar `/root/firewall.bak.*` |
| Actualización de Veta | automático en `upgrade.sh`; manual: poner `VETA_VERSION=$(cat deploy/.previous-version)` en `.env` y `sudo deploy/scripts/up.sh`; datos: 11.2 con `--set` |
| Datos de PostgreSQL | 11.2 a una hora anterior (con `--target-timeline=current` si ya hubo una restauración) o el `vzdump` protegido |
| VM completa | 11.1 desde `pbs03-veta.sp`, o desde pbs01 (namespace `veta`) si pbs03 no está |
| Trabajo `vzdump` | `pvesh delete /cluster/backup/veta-pbs03`; si excluyó a Veta de un trabajo existente, quite el VMID de su `exclude` |
| Almacenamiento `pbs03-veta.sp` | `pvesm remove pbs03-veta.sp` (**borra el archivo de clave**: guárdelo antes) |
| *Sync job* / *prune* / *verify* | `proxmox-backup-manager sync-job remove pbs03-veta-a-pbs01` (en pbs01); `prune-job remove veta-retencion`, `verify-job remove veta-verify` |
