# Runbook: despliegue de Veta en Proxmox VE con respaldos verificables

## Objetivo

Dejar Veta funcionando en una VM Ubuntu Server LTS sobre el nodo Proxmox VE
9.3 de Supellex, con estas condiciones:

- Acceso solo desde la LAN (`192.168.40.0/24`) o desde Tailscale. Nunca desde
  internet.
- Tres capas de respaldo:
  1. pgBackRest dentro de la VM: PITR de PostgreSQL.
  2. `vzdump` de la VM completa a `pbs03.sp`.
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
| PBS principal | `pbs03.sp`: destino del `vzdump` |
| PBS fuera del sitio | `pbs01.sp`: recibe la copia por *sync job* (pull) desde pbs03 |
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

1. Revise lo que ya existe:

   ```
   # cat /etc/pve/firewall/cluster.fw 2>/dev/null
   # cat /etc/pve/nodes/$(hostname)/host.fw 2>/dev/null
   # pve-firewall status
   ```

2. Encienda el firewall de Datacenter sin cambiar el tráfico del nodo. Si
   `cluster.fw` ya existe, agregue solo lo que falte en `[OPTIONS]`:

   ```
   # cat >/etc/pve/firewall/cluster.fw <<'EOF'
   [OPTIONS]
   enable: 1
   policy_in: ACCEPT
   policy_out: ACCEPT
   EOF
   ```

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
     choca con alguna red de Supellex. `VETA_TRUSTED_PROXIES` se arma con
     `VETA_CADDY_IP`: Veta toma la IP del cliente desde `X-Forwarded-For`
     solo si la petición viene de Caddy.

   Verificación (las dos líneas deben dar el resultado indicado):

   ```
   $ stat -c '%a %U' .env                 # → 600 root
   $ sudo grep -c '=CHANGE_ME$' .env      # → 0
   ```

3. Construya las imágenes en la VM. La de `db` es Ubuntu 26.04 con
   `postgresql-18` y `pgbackrest` del archivo de Ubuntu:

   ```
   $ sudo docker compose build
   ```

   Si la imagen de Veta se publica en un registro, puede usar
   `sudo docker compose pull veta` en lugar de construirla.

4. Levante el stack. El orden es: `db` sano → `migrate` (`veta migrate up`, una
   sola vez) → `veta` → `caddy`.

   ```
   $ sudo docker compose up -d
   $ sudo docker compose ps
   ```

   Verificación: `db`, `veta` y `caddy` aparecen como `running (healthy)` o
   `running`, y `migrate` como `exited (0)`.

   ```
   $ curl -sS --resolve veta.supellex.lan:443:<IP_LAN_VM> -k https://veta.supellex.lan/healthz
   {"status":"ok"}
   $ curl -sS --resolve veta.supellex.lan:443:<IP_TS_VM> -k https://veta.supellex.lan/healthz
   {"status":"ok"}
   ```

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

## 7. Respaldos dentro de la VM: pgBackRest

PostgreSQL archiva cada WAL en el repositorio de pgBackRest (volumen
`pgbackrest-repo`, `archive_command = 'pgbackrest --stanza=veta archive-push %p'`).
`archive_timeout = 60` limita la pérdida de datos en un PITR a cerca de un
minuto.

| Qué | Cuándo | Dónde |
|---|---|---|
| `backup.sh full` (+ `pgbackrest verify`) | domingos a las 02:00 | `veta-backup.timer` |
| `backup.sh diff` (+ `pgbackrest verify`) | lunes a sábado a las 02:00 | `veta-backup.timer` |
| Retención | `repo1-retention-full=4`: 4 completos (~4 semanas de PITR); los diferenciales y el WAL vencen con su completo | `deploy/postgres/pgbackrest.conf` |

1. Instale el timer:

   ```
   $ sudo cp /opt/veta/deploy/systemd/veta-backup.* /etc/systemd/system/
   $ sudo systemctl daemon-reload
   $ sudo systemctl enable --now veta-backup.timer
   $ systemctl list-timers veta-backup.timer
   ```

2. Haga el primer completo a mano y verifique:

   ```
   $ sudo /opt/veta/deploy/scripts/backup.sh full
   ```

   La salida termina en `==> backup full OK`. El script falla si
   `pgbackrest verify` no informa `status: ok`.

3. Revise el estado en cualquier momento:

   ```
   $ cd /opt/veta/deploy && sudo docker compose exec db pgbackrest --stanza=veta info
   $ journalctl -u veta-backup.service --since -2d
   ```

El repositorio vive dentro del disco de la VM. Sale del sitio gracias al
`vzdump` (paso 8) y al *sync* hacia pbs01 (paso 9).

## 8. `vzdump` de la VM a `pbs03.sp`

1. **Revise primero lo que ya existe.** No duplique trabajos.

   ```
   # cat /etc/pve/jobs.cfg
   # grep -A8 '^pbs:' /etc/pve/storage.cfg
   # pvesm status | grep -E 'pbs0[13]\.sp'
   ```

   `pbs01.sp` y `pbs03.sp` muestran el mismo espacio usado (~1,57 TB). Puede
   ser que ya exista un *sync* entre ellos, o que las dos entradas apunten al
   mismo servidor o datastore. En `storage.cfg`, compare `server` y
   `datastore`. Si son iguales, aclárelo antes de seguir: la copia "fuera del
   sitio" no existiría.

2. **Retención: en PBS 4.x, la maneja PBS.** Puede ponerse en el trabajo de
   PVE (`prune-backups`), pero aquí se configura como *prune job* en pbs03
   (paso 8.4) y el trabajo de PVE queda con `keep-all=1`. Así:
   - hay una sola política;
   - la limpieza no depende del nodo;
   - el usuario o token de PVE en pbs03 no necesita `Datastore.Prune`, de modo
     que un nodo comprometido no puede borrar respaldos.

   Si el trabajo existente de PVE ya tiene `prune-backups` para otras VMs,
   déjelo como está y no incluya a Veta en él.

3. Cree el trabajo diario a las 03:00, en modo `snapshot`, solo hacia
   `pbs03.sp`:

   ```
   # pvesh create /cluster/backup --id veta-pbs03 \
       --vmid <VMID> --storage pbs03.sp --mode snapshot \
       --schedule '03:00' --enabled 1 --repeat-missed 1 \
       --prune-backups keep-all=1 \
       --fleecing enabled=1,storage=zfs01.sp \
       --notes-template '{{guestname}} {{vmid}}' \
       --comment 'Veta: diario 03:00 a pbs03 (retención en PBS)'
   # cat /etc/pve/jobs.cfg
   ```

   `fleecing` guarda en el nodo los bloques que la VM escribe durante el
   respaldo. Sin esa opción, como pbs03 está en otra sede y se llega por VPN,
   la VM escribiría a la velocidad del enlace mientras dura el `vzdump`.
   En modo `snapshot`, el agente QEMU congela los sistemas de archivos un
   instante, y PostgreSQL arranca de esa copia como después de un corte de
   luz. Lo consistente para la base de datos es el repositorio de pgBackRest
   que viaja dentro de la VM.

   **Primer respaldo:** es completo y cruza la VPN entre sedes. Lance el
   primero fuera de horario (por ejemplo un viernes en la noche) y
   obsérvelo:

   ```
   # vzdump <VMID> --storage pbs03.sp --mode snapshot --fleecing enabled=1,storage=zfs01.sp
   ```

   Los siguientes son incrementales: el *dirty bitmap* de QEMU envía solo los
   bloques cambiados mientras la VM no se apague.

4. En **pbs03** (como root), active la verificación posterior y la
   retención:

   ```
   # proxmox-backup-manager datastore list
   # proxmox-backup-manager prune-job list
   # proxmox-backup-manager verify-job list
   # proxmox-backup-manager datastore update <DATASTORE_PBS03> --verify-new true
   # proxmox-backup-manager prune-job create veta-retencion --store <DATASTORE_PBS03> \
       --schedule '05:00' --keep-daily 7 --keep-weekly 4 --keep-monthly 6   # (verificar) filtro por grupo
   # proxmox-backup-manager verify-job create veta-verify --store <DATASTORE_PBS03> \
       --schedule '04:30' --ignore-verified true --outdated-after 30
   ```

   - `verify-new true` verifica cada respaldo apenas termina. Es la
     "verificación posterior".
   - El *verify job* vuelve a verificar cada 30 días.
   - **(verificar)** Un *prune job* aplica a todo el datastore, o a un
     *namespace* con `--ns`. No acepta filtro por grupo. Si en el datastore
     hay respaldos de otras VMs con otra retención, use un *namespace* propio
     para Veta (opción `namespace` del almacenamiento PBS en PVE) o un
     `prune-job` que ya cubra a todos.
   - Programe la recolección de basura después del *prune*, si no existe:
     `proxmox-backup-manager datastore update <DATASTORE_PBS03> --gc-schedule '05:30'`.

5. **Cifrado del lado del cliente (recomendado).** pbs03 y pbs01 están en
   otras sedes. Con cifrado, quien tenga acceso a esos servidores no puede
   leer la base de datos.

   > **Advertencia: sin la clave, los respaldos no se pueden recuperar.**
   > Perder la clave equivale a perder todos los respaldos cifrados. Nadie
   > puede recuperarlos, tampoco Proxmox. Además, al borrar el almacenamiento
   > de PVE se borra su archivo de clave.
   >
   > El cifrado se configura **por almacenamiento**. Al activarlo en
   > `pbs03.sp`, **todas** las VMs que respaldan ahí pasan a cifrarse. El
   > primer respaldo de cada una no se deduplica contra los anteriores y sube
   > completo por la VPN. Si eso no es aceptable, agregue una segunda entrada
   > PBS al mismo servidor solo para Veta (con `--namespace veta`) y apunte el
   > trabajo del paso 8.3 a ella.

   ```
   # pvesm set pbs03.sp --encryption-key autogen
   # ls -l /etc/pve/priv/storage/pbs03.sp.enc
   # proxmox-backup-client key paperkey /etc/pve/priv/storage/pbs03.sp.enc --output-format text > /root/pbs03.sp-paperkey.txt
   ```

   **Custodia de la clave (obligatoria, el mismo día):**
   - Copie el contenido de `/etc/pve/priv/storage/pbs03.sp.enc` al gestor de
     contraseñas de la empresa.
   - Imprima `pbs03.sp-paperkey.txt` (QR + texto), guárdelo en un sobre
     cerrado en la caja fuerte de una sede distinta a la del nodo y borre el
     archivo: `shred -u /root/pbs03.sp-paperkey.txt`.
   - **Nunca** deje la clave solo en el nodo: si el nodo se pierde, la clave
     se pierde con él.
   - Para restaurar desde pbs01 en otra sede, el PVE de esa sede necesita la
     misma clave: `pvesm set pbs01.sp --encryption-key <archivo.enc>`.

6. Verificación, al día siguiente:

   ```
   # pvesm list pbs03.sp --vmid <VMID>
   ```

   En la interfaz de pbs03 (*Datastore → Content*), el respaldo debe aparecer
   con el estado de verificación en verde y, si está cifrado, con el candado.

## 9. Copia fuera del sitio: pbs01 trae los respaldos de pbs03

El *sync job* se crea **en pbs01** (modo *pull*) y corre **después** de la
ventana de verificación de pbs03: `vzdump` 03:00 → `verify-new` → *verify
job* 04:30 → *prune* 05:00 → GC 05:30.

1. Revise si ya existe (vea la observación del paso 8.1):

   ```
   # proxmox-backup-manager remote list
   # proxmox-backup-manager sync-job list
   ```

   Si ya hay un *sync* de todo el datastore de pbs03, no cree otro. Solo
   confirme el horario y que `remove-vanished` sea `false`.

2. Si no existe, en pbs03 cree un usuario con permiso de solo lectura
   (`DatastoreReader` sobre `/datastore/<DATASTORE_PBS03>`) y anote la huella
   del certificado de pbs03 (`proxmox-backup-manager cert info | grep Fingerprint`).
   Luego, en pbs01:

   ```
   # proxmox-backup-manager remote create pbs03 --host <IP_PBS03> \
       --userid 'sync@pbs' --password '<CONTRASEÑA>' --fingerprint '<HUELLA_PBS03>'
   # proxmox-backup-manager sync-job create pbs03-a-pbs01 \
       --remote pbs03 --remote-store <DATASTORE_PBS03> --store <DATASTORE_PBS01> \
       --schedule '06:30' --remove-vanished false \
       --group-filter group:vm/<VMID> \
       --rate-in 20MiB
   ```

   - `--group-filter group:vm/<VMID>` limita la copia a Veta. Quítelo si se
     quieren todas las VMs.
   - `--rate-in` evita saturar la VPN durante el día mientras corre el primer
     *sync*, que es completo. Ajústelo al enlace.
   - Dé a pbs01 su propio *prune job* (igual o más largo, por ejemplo
     `--keep-daily 7 --keep-weekly 4 --keep-monthly 12`), su propia GC y un
     *verify job* semanal. Con `remove-vanished false`, lo que se borra en
     pbs03 no se borra en pbs01.

3. Verificación, al día siguiente, en pbs01:

   ```
   # proxmox-backup-manager sync-job list
   # proxmox-backup-manager task list --limit 20 | grep -i sync   # (verificar)
   ```

   En la interfaz de pbs01 debe aparecer el grupo `vm/<VMID>` con la fecha del
   día.

## 10. Prueba de restauración trimestral

Primero de enero, abril, julio y octubre (o después de cada actualización
mayor):

1. En la VM: restaurar PostgreSQL a un contenedor desechable. No toca el
   volumen de producción, monta el repositorio en solo lectura y corre sin
   red.

   ```
   $ sudo /opt/veta/deploy/scripts/restore-test.sh
   $ sudo /opt/veta/deploy/scripts/restore-test.sh --target "$(date -u -d '-1 day' '+%F %T')+00"
   ```

   Cada ejecución debe terminar en `RESTORE OK`.

2. En el nodo: restaurar la VM desde pbs03 a un VMID nuevo, **con la red
   desconectada** para no duplicar la IP, y comprobar que arranca (ver 11.1,
   variante de prueba).
3. Registre el resultado en el acta de TI: fecha, respaldo usado, duración,
   `RESTORE OK` (sí/no), quién la hizo e incidencias.

---

## 11. Restauración completa

> **Antes de cualquier restauración destructiva:**
> 1. Tome un respaldo del estado actual, aunque esté dañado, para poder
>    volver atrás:
>    `# vzdump <VMID> --storage pbs03.sp --mode snapshot --notes-template 'antes de restaurar'`.
> 2. Anote el respaldo que va a restaurar y la hora objetivo.
> 3. Avise a los usuarios y detenga el uso de Veta.

### 11.1 Restaurar la VM desde PBS (`qmrestore`)

1. Liste los respaldos:

   ```
   # pvesm list pbs03.sp --vmid <VMID>
   ```

   Si pbs03 no está disponible, use `pbs01.sp`.

2. **Variante de prueba** (no destructiva): restaure a un VMID nuevo sin red.

   ```
   # qmrestore pbs03.sp:backup/vm/<VMID>/<FECHA_ISO> <VMID_PRUEBA> --storage zfs01.sp --unique 1
   # qm set <VMID_PRUEBA> --net0 virtio,bridge=vmbr0,firewall=1,link_down=1 --onboot 0
   # qm start <VMID_PRUEBA>
   ```

   Revise el arranque por la consola y luego `qm stop <VMID_PRUEBA>` y
   `qm destroy <VMID_PRUEBA>`.

3. **Variante de reemplazo** (destructiva: sobrescribe la VM actual).

   ```
   # qm shutdown <VMID> --timeout 120 || qm stop <VMID>
   # qmrestore pbs03.sp:backup/vm/<VMID>/<FECHA_ISO> <VMID> --storage zfs01.sp --force 1
   # qm start <VMID>
   ```

   PVE 9.3 compara el `uid` del respaldo con el de la VM existente y rechaza
   la restauración si son distintos (VMID reutilizado). Solo si está seguro de
   que es la VM correcta, agregue `--allow-identity-mismatch 1`. Con
   `--live-restore 1`, la VM arranca mientras se restaura. Es útil si el enlace
   con el PBS es lento, pero si la restauración falla a mitad de camino, la VM
   queda inutilizable.

4. Verificación: `curl -k https://veta.supellex.lan/healthz` responde
   `{"status":"ok"}`. Luego corra `restore-test.sh`.

**Rollback:** restaure con `qmrestore` el respaldo "antes de restaurar" del
recuadro inicial.

**Desastre en la sede del nodo:** en otro PVE, agregue `pbs01.sp` (con la
clave de cifrado del paso 8.5) y restaure desde ahí con el mismo
`qmrestore`. Revise `cpu`, `vmbr0` y las IP de la nueva red. Luego actualice
`VETA_BIND_IP_LAN` y `VETA_BIND_IP_TS` en `.env`, y el DNS.

### 11.2 Restaurar PostgreSQL a un punto en el tiempo (pgBackRest)

Úselo cuando la VM está sana pero los datos no: un borrado o una
actualización con errores. Probado de punta a punta con el stack de este
repositorio.

> **Destructivo:** sobrescribe el volumen `pgdata` de producción. Antes,
> haga el `vzdump` del recuadro inicial y ensaye la misma hora objetivo con
> `restore-test.sh --target`, que no toca producción.

```
$ cd /opt/veta/deploy
$ sudo ./scripts/restore-test.sh --target "2026-12-19 14:30:00-05"          # ensayo: debe dar RESTORE OK
$ sudo docker compose exec db pgbackrest --stanza=veta info                    # respaldos disponibles
$ sudo docker compose stop caddy veta db
$ sudo docker compose run --rm --no-deps db \
    pgbackrest --stanza=veta --delta --type=time "--target=2026-12-19 14:30:00-05" \
    --target-action=promote restore
$ sudo docker compose up -d
$ sudo docker compose logs db | tail -20            # "waiting for recovery to finish" y luego listo
$ sudo ./scripts/backup.sh full                     # nueva línea de tiempo: respaldo completo inmediato
```

- Para volver a un respaldo concreto en lugar de una hora, use
  `--set=<ETIQUETA> --type=immediate --target-action=promote`, por ejemplo
  la etiqueta previa a una actualización que imprime `upgrade.sh`.
- La entrada del contenedor `db` espera a que termine la recuperación y
  ascienda la base antes de aceptar conexiones. `migrate` vuelve a correr y
  no hace nada si el esquema ya está al día.

**Rollback:** si el resultado no es el esperado, repita con otra hora
objetivo: el repositorio no cambia al restaurar. Si el repositorio también
está dañado, use el `vzdump` del recuadro inicial (11.1).

## 12. Actualizar Veta

```
$ cd /opt/veta && sudo git fetch --tags && sudo git checkout <vNUEVA>
$ cd deploy && sudo docker compose build          # o: imagen ya publicada
$ sudo ./scripts/upgrade.sh --no-pull <vNUEVA>     # sin --no-pull si la imagen viene del registro
```

`upgrade.sh` hace esto:

1. Guarda la versión actual en `deploy/.previous-version`.
2. Hace `backup.sh full`.
3. Hace `pull` (si no se usa `--no-pull`), `migrate up`, `up -d` y el health
   check.

Si algo falla, vuelve a la imagen anterior e imprime la etiqueta del
respaldo previo. Las migraciones **no** se deshacen con `down`: si la versión
anterior no funciona con el esquema nuevo, restaure ese respaldo como en 11.2
(`--set=<ETIQUETA> --type=immediate`).

`veta migrate up` es seguro aunque dos procesos lo ejecuten a la vez: un
*advisory lock* de PostgreSQL los serializa.

---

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
| `docker compose up` dice `required variable VETA_BIND_IP_TS is missing` | falta `VETA_BIND_IP_TS` en `.env` | complétela con `tailscale ip -4` |
| Caddy no arranca: `cannot assign requested address` | la IP de Tailscale no existía cuando subió Docker | revise el sysctl del paso 4.3; `sudo docker compose up -d caddy` |
| `migrate` termina con error y `veta` no arranca | `sudo docker compose logs migrate` | corrija la causa; `sudo docker compose up -d` vuelve a correr `migrate` |
| `migrate` espera "failed to acquire lock" | otro `migrate up` tiene el *advisory lock* | espere (reintenta hasta 5 min); revise `SELECT * FROM pg_locks WHERE locktype='advisory'` |
| `backup.sh` falla en `verify` | `sudo docker compose exec db pgbackrest --stanza=veta verify --output=text --verbose` | revise los archivos marcados; haga un `full` nuevo |
| `archive-push` falla (WAL se acumula en `pgdata/pg_wal`) | `sudo docker compose exec db pgbackrest --stanza=veta check` | revise espacio (`df -h`) y el log de `db`; mientras el archivado falle, PostgreSQL no borra los WAL |
| El audit_log muestra la IP de Caddy | `VETA_TRUSTED_PROXIES` no coincide con `VETA_CADDY_IP` | deje los dos valores por defecto o cámbielos juntos |
| Navegador: "conexión no privada" | raíz de Caddy no instalada o nombre distinto de `VETA_HOSTNAME` | instale la raíz; entre siempre por `veta.supellex.lan` |
| Peticiones rechazadas con 403 desde el navegador | el `Origin` no coincide con `VETA_BASE_URL` | use el nombre de `VETA_HOSTNAME`, no la IP |
| `zfs01.sp` por encima del 80 % | `zpool list zfs01.sp` | libere espacio o mueva el disco: `qm disk move <VMID> scsi0 freespace.sp --format qcow2 --delete 1` (verificar) |
| El `vzdump` tarda horas | primer respaldo completo por la VPN | normal la primera vez; luego es incremental. Si la VM se apaga, el *dirty bitmap* se pierde y el siguiente vuelve a leer todo el disco (solo envía lo que cambió) |

## Rollback (resumen)

| Cambio | Cómo volver |
|---|---|
| Firewall (paso 3) | `enable: 0` en `cluster.fw` / `<VMID>.fw`, o restaurar `/root/firewall.bak.*` |
| Actualización de Veta | automático en `upgrade.sh`; manual: `VETA_VERSION=$(cat deploy/.previous-version)` en `.env` y `sudo docker compose up -d`; datos: 11.2 con `--set` |
| Datos de PostgreSQL | 11.2 a una hora anterior |
| VM completa | 11.1 desde pbs03, o desde pbs01 si pbs03 no está |
| Trabajo `vzdump` | `pvesh delete /cluster/backup/veta-pbs03` |
| *Sync job* | `proxmox-backup-manager sync-job remove pbs03-a-pbs01` |
