# Fase 0 — Plataforma Veta: Plan de implementación

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Dejar operativo el núcleo de Veta. Al terminar, el equipo de Supellex entra con usuario, contraseña y 2FA; se administran usuarios, roles, sedes y terceros con auditoría completa, dentro del layout de marca (opción A); y el sistema corre en una VM de Proxmox con respaldos verificables.

**Architecture:** Monolito modular en Go con un solo binario (`veta`), que expone una API JSON bajo `/api/v1` y sirve la SPA React compilada y embebida con `embed`. PostgreSQL es la única dependencia de datos. Las migraciones van embebidas y se ejecutan con `veta migrate`. Cada dominio vive en `internal/<dominio>` y solo se comunica por servicios. Toda escritura pasa por la auditoría en la misma transacción.

**Tech Stack:**
- Go 1.27 (`go.mod`: `go 1.27`, `toolchain go1.27.5`), `net/http` estándar, `log/slog`.
- `github.com/jackc/pgx/v5` v5.13.0, `sqlc` v1.31.1 (como `tool` en `go.mod`), `github.com/pressly/goose/v3` v3.30.2.
- `golang.org/x/crypto` v0.62.0 (argon2), `github.com/pquerna/otp` v1.5.0.
- PostgreSQL 18 en producción (las pruebas corren en cualquier ≥ 16).
- Web: React 19.3, Vite 8.4, TypeScript, Tailwind CSS 4.3, Vitest 5.1, `@fontsource/playfair` y `@fontsource/poppins` 5.3.1 (fuentes autoalojadas, sin CDN de Google).
- Despliegue: Docker Compose (veta + `postgres:18` con pgBackRest + Caddy) en una VM Ubuntu Server LTS sobre Proxmox VE, con vzdump a PBS.

**Spec:** `docs/superpowers/specs/2026-12-19-supellex-portal-design.md` (secciones 5, 6.1, 6.2, 11, 12 y 13 —fase 0—).

## Global Constraints

- Idioma de la interfaz: **español**. Código, identificadores, logs y mensajes de commit: **inglés**.
- Moneda COP. Montos en `numeric(18,2)`; nunca `float64` para dinero. En la fase 0 no hay montos.
- Contraseñas con **Argon2id**. Sesión en cookie `HttpOnly`, `Secure`, `SameSite=Strict`.
- **2FA TOTP obligatorio** para los roles de finanzas y administración (spec 6.1).
- **Auditoría** de toda escritura: quién, cuándo, desde dónde, antes y después. La tabla es de solo inserción (spec 5.3).
- Secretos solo por variables de entorno; nunca en el repositorio. `.env.example` sin valores reales.
- Tokens de marca exactos (spec 11):
  - Marca `#77614f`; escala 50 `#d8cdc4`, 100 `#ccbeb2`, 200 `#c0ae9f`, 300 `#ab9481`, 400 `#9b7f68`, 600 `#4c3e33`, 700 `#342a22`, 800 `#15110e`.
  - Claro `#E2E0DC`, gris suave `#f1efee`, oscuro `#000000`, títulos oscuros `#E2E0DC`, texto atenuado `#b3b3b3`.
  - Títulos en Playfair, texto en Poppins.
- Accesibilidad: el texto pequeño sobre fondo claro usa `#77614f` o un tono más oscuro, nunca `#9b7f68`. Objetivos táctiles ≥ 44 px.
- Roles iniciales (spec 6.1): Gerencia, Administrador del sistema, Asesor comercial, Diseñador (D360), Contador, Auxiliar contable, Producción/Bodega, Compras, Talento humano.
- Sedes iniciales:
  - `BAQ` Barranquilla, Calle 76 # 74-34, municipio DANE `08001`.
  - `BOG` Bogotá, Calle 81 # 8-29, municipio DANE `11001`.
- El portal **no** queda expuesto a internet: se accede solo por LAN o Tailscale (spec 10 y 12).
- Calidad: `gofmt`, `go vet` y `staticcheck` limpios; `shellcheck` limpio en scripts; `set -euo pipefail` en Bash.

## Review Focus

1. **Correo con mayúsculas y espacios al iniciar sesión** (`  Ana@Supellex.co `): debe autenticar el mismo usuario. El correo se normaliza a `trim` + minúsculas y la columna es `citext`. Prueba en la Tarea 5.
2. **Fuerza bruta y enumeración de usuarios:**
   - Tras 5 fallos seguidos, la cuenta se bloquea 15 minutos, aunque luego llegue la contraseña correcta.
   - Un correo inexistente responde igual y en tiempo comparable a una contraseña errada.
   - Prueba en la Tarea 5.
3. **Sesión de un usuario desactivado o con roles cambiados:** al desactivar a alguien, sus sesiones abiertas dejan de funcionar en la siguiente petición. Al quitarle un permiso, la siguiente petición ya lo rechaza (sin caché de permisos en la sesión). Prueba en la Tarea 7.
4. **Documento de tercero duplicado o mal escrito** (`800.197.268-4`, `800197268`, `NIT 800197268`): todas las formas se normalizan a los mismos dígitos. Se rechaza el duplicado por (tipo, número) y se rechaza un DV escrito que no coincida con el calculado. Prueba en la Tarea 9.
5. **Quitarse a sí mismo el último acceso de administración:** el sistema impide desactivar o dejar sin el rol "Administrador del sistema" al último usuario activo que lo tiene. Prueba en la Tarea 7.

---

## Estructura de archivos

```
go.mod / go.sum                      módulo github.com/f3rn4ndo09/veta
Makefile                             build, test, lint, sqlc, web
cmd/veta/main.go                     subcomandos: serve | migrate | admin
internal/platform/config/            carga y valida variables de entorno
internal/platform/db/                pool pgx, transacciones, migraciones embebidas
internal/platform/db/migrations/     *.sql de goose (todas las tablas de la fase 0)
internal/platform/db/testdb/         base de datos aislada por prueba
internal/platform/httpx/             router, middlewares, errores JSON, request ID
internal/platform/crypto/            AES-GCM para secretos en reposo
internal/platform/audit/             registro y consulta de auditoría
internal/platform/auth/              contraseñas, sesiones, login, TOTP
internal/platform/rbac/              catálogo de permisos, roles, autorizador
internal/platform/users/             administración de usuarios
internal/core/sedes/                 sedes
internal/core/terceros/              terceros, DV, normalización de documentos
internal/web/                        embed de web/dist + fallback SPA
web/                                 SPA React (Vite + Tailwind v4)
deploy/                              Dockerfile, compose, Caddyfile, postgres+pgBackRest, scripts
docs/ops/despliegue-proxmox.md       runbook: VM, red, respaldos, restauración, rollback
.github/workflows/ci.yml             pruebas Go + web + build de imagen
```

Cada paquete de dominio tiene `service.go` (lógica), `http.go` (handlers), `queries.sql` (fuente de sqlc) y su `*_test.go`. El código generado por sqlc va en `internal/<pkg>/dbq/`.

---

### Task 1: Esqueleto del proyecto, configuración y health check

**Files:**
- Create: `go.mod`, `Makefile`, `.gitignore`, `.env.example`, `cmd/veta/main.go`, `internal/platform/config/config.go`, `internal/platform/httpx/server.go`, `internal/platform/httpx/errors.go`, `internal/platform/httpx/middleware.go`, `.github/workflows/ci.yml`
- Test: `internal/platform/config/config_test.go`, `internal/platform/httpx/server_test.go`

**Interfaces:**
- Produces:
  - `config.Load(getenv func(string) string) (Config, error)`.
  - `Config{DatabaseURL string; ListenAddr string; BaseURL string; EncryptionKey []byte; SessionIdleTimeout, SessionAbsoluteTimeout time.Duration; Env string}`. Variables: `VETA_DATABASE_URL`, `VETA_LISTEN_ADDR` (por defecto `:8080`), `VETA_BASE_URL`, `VETA_ENCRYPTION_KEY` (base64 de 32 bytes), `VETA_SESSION_IDLE` (por defecto `30m`), `VETA_SESSION_ABSOLUTE` (por defecto `12h`), `VETA_ENV` (`dev`|`prod`).
  - `httpx.NewServer(cfg config.Config, logger *slog.Logger, routes func(mux *http.ServeMux)) *http.Server`.
  - `httpx.WriteError(w http.ResponseWriter, status int, code, message string)`. Cuerpo: `{"error":{"code":"...","message":"..."}}`.
  - `httpx.RequestID(next http.Handler) http.Handler`. Lee o genera `X-Request-ID` y lo guarda en el contexto: `httpx.RequestIDFrom(ctx) string`.
  - `httpx.ClientIP(r *http.Request) string`. Usa `X-Forwarded-For` solo si `RemoteAddr` es de un proxy confiable (variable `VETA_TRUSTED_PROXIES`, CIDR separados por coma).

- [ ] **Step 1: Write the failing tests**
  - `TestLoad_RequiresDatabaseURLAndKey`: con el entorno vacío devuelve un error que menciona `VETA_DATABASE_URL` y `VETA_ENCRYPTION_KEY`.
  - `TestLoad_RejectsShortKey`: un base64 de 16 bytes → error `"VETA_ENCRYPTION_KEY must decode to 32 bytes"`.
  - `TestLoad_Defaults`: `ListenAddr == ":8080"`, `SessionIdleTimeout == 30*time.Minute`, `SessionAbsoluteTimeout == 12*time.Hour`.
  - `TestHealthz`: `GET /healthz` → 200 con cuerpo `{"status":"ok"}` y cabecera `X-Request-ID` no vacía.
- [ ] **Step 2:** Run `go test ./internal/platform/...` → FAIL (paquetes inexistentes).
- [ ] **Step 3: Implement** `config.Load`, `httpx.*` y `cmd/veta/main.go`. Este último despacha `serve`, `migrate` y `admin` con `flag.NewFlagSet` por subcomando (sin librería CLI externa); `serve` registra `/healthz` y el apagado ordenado con `signal.NotifyContext` usa un tiempo de gracia de 15 s. En `go.mod` va `tool github.com/sqlc-dev/sqlc/cmd/sqlc` y `tool honnef.co/go/tools/cmd/staticcheck`. El `Makefile` tiene los objetivos `test`, `lint` (`gofmt -l`, `go vet`, `go tool staticcheck`), `sqlc`, `web`, `build` y `run`. CI: job Go (`make lint test`, con un servicio `postgres:18`) y job web (`npm ci && npm test && npm run build`).
- [ ] **Step 4:** Run `go test ./internal/platform/... && make lint` → PASS sin hallazgos.
- [ ] **Step 5: Commit** `feat: project skeleton, config loading and health check`

---

### Task 2: Base de datos, migraciones embebidas y BD de prueba aislada

**Files:**
- Create: `internal/platform/db/db.go`, `internal/platform/db/migrate.go`, `internal/platform/db/migrations/00001_init.sql`, `internal/platform/db/testdb/testdb.go`, `sqlc.yaml`
- Test: `internal/platform/db/migrate_test.go`

**Interfaces:**
- Produces:
  - `db.Open(ctx context.Context, url string) (*pgxpool.Pool, error)`. Hace ping y fija `application_name=veta`.
  - `db.InTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error`. Hace commit, o rollback ante un error o un panic.
  - `db.Migrate(ctx context.Context, pool *pgxpool.Pool, direction string) error`. `direction` es `up`, `down` o `status`, sobre migraciones embebidas con goose y `embed.FS`.
  - `testdb.New(t *testing.T) *pgxpool.Pool`. Crea una base `veta_test_<random>` a partir de `VETA_TEST_DATABASE_URL`, aplica todas las migraciones y la elimina en `t.Cleanup`. Si la variable no está, hace `t.Skip("VETA_TEST_DATABASE_URL not set")`.
- `00001_init.sql`: `CREATE EXTENSION IF NOT EXISTS citext; CREATE EXTENSION IF NOT EXISTS pgcrypto;` más un `Down` simétrico.

- [ ] **Step 1: Write the failing test** `TestMigrate_UpDownUp`: aplica `up`, luego `down` hasta 0 y de nuevo `up`, sin error. Después del segundo `up`, `SELECT extname FROM pg_extension` incluye `citext`.
- [ ] **Step 2:** Run `VETA_TEST_DATABASE_URL=postgres://... go test ./internal/platform/db/...` → FAIL.
- [ ] **Step 3: Implement** las funciones anteriores. `sqlc.yaml` usa el motor `postgresql`, el esquema `internal/platform/db/migrations` y una sección `sql` por paquete de dominio (las agregan las tareas siguientes), con `sql_package: pgx/v5`.
- [ ] **Step 4:** Run el mismo comando → PASS. Agrega al `Makefile` el objetivo `migrate` (`go run ./cmd/veta migrate up`).
- [ ] **Step 5: Commit** `feat: postgres pool, embedded goose migrations, isolated test databases`

---

### Task 3: Auditoría de solo inserción

**Files:**
- Create: `internal/platform/db/migrations/00002_audit.sql`, `internal/platform/audit/audit.go`, `internal/platform/audit/queries.sql`, `internal/platform/audit/http.go`
- Test: `internal/platform/audit/audit_test.go`

**Interfaces:**
- Consumes: `db.InTx`, `testdb.New`, `httpx.RequestIDFrom`, `httpx.ClientIP`.
- Produces:
  - `audit.Actor{UserID *uuid.UUID; IP string; UserAgent string; RequestID string}`.
  - `audit.WithActor(ctx, audit.Actor) context.Context` y `audit.ActorFrom(ctx) audit.Actor`.
  - `audit.Record(ctx context.Context, tx pgx.Tx, e audit.Entry) error`, con `Entry{Action string; Entity string; EntityID string; Before, After any}`. `Before` y `After` se serializan a `jsonb`; los campos con etiqueta `audit:"-"` se omiten (para hashes y secretos).
  - `audit.List(ctx, pool, audit.Filter{Entity, EntityID string; UserID *uuid.UUID; From, To time.Time; Limit, Offset int}) ([]audit.Record, int, error)`.
  - Ruta `GET /api/v1/audit`, protegida por el permiso `sistema.auditoria.ver` (la Tarea 7 conecta el middleware).
- Tabla `audit_log(id bigserial pk, at timestamptz default now(), user_id uuid null, ip inet null, user_agent text, request_id text, action text not null, entity text not null, entity_id text not null, before jsonb, after jsonb)`, con índices `(entity, entity_id)`, `(user_id, at)` y `(at)`. Un trigger `BEFORE UPDATE OR DELETE OR TRUNCATE` lanza la excepción `'audit_log is append-only'`.

- [ ] **Step 1: Write the failing tests**
  - `TestRecord_StoresActorAndDiff`: dentro de `InTx` registra `{Action:"update", Entity:"sede", EntityID:"BAQ", Before:{"name":"A"}, After:{"name":"B"}}` con un actor de IP `10.0.0.5`. `List` devuelve 1 registro con esos valores y `IP == "10.0.0.5"`.
  - `TestRecord_OmitsTaggedFields`: un struct con `PasswordHash string \`audit:"-"\`` no aparece en `after`.
  - `TestAuditLog_IsAppendOnly`: `UPDATE audit_log SET action='x'` y `DELETE FROM audit_log` devuelven un error que contiene `append-only`.
  - `TestRecord_RolledBackWithTx`: si `fn` devuelve un error después de `Record`, no queda registro.
- [ ] **Step 2:** Run `go test ./internal/platform/audit/...` → FAIL.
- [ ] **Step 3: Implement** la migración, `sqlc` (`make sqlc`) y las funciones listadas.
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: append-only audit log recorded inside business transactions`

---

### Task 4: Usuarios, hashing Argon2id y cifrado de secretos

**Files:**
- Create: `internal/platform/db/migrations/00003_users.sql`, `internal/platform/crypto/aead.go`, `internal/platform/auth/password.go`, `internal/platform/users/service.go`, `internal/platform/users/queries.sql`
- Test: `internal/platform/crypto/aead_test.go`, `internal/platform/auth/password_test.go`, `internal/platform/users/service_test.go`

**Interfaces:**
- Consumes: `audit.Record`, `db.InTx`.
- Produces:
  - `crypto.NewAEAD(key []byte) (*crypto.AEAD, error)`, `(*AEAD).Seal(plain []byte) []byte` y `(*AEAD).Open(sealed []byte) ([]byte, error)`. Usa AES-256-GCM con nonce aleatorio antepuesto.
  - `auth.HashPassword(pw string) (string, error)` y `auth.VerifyPassword(pw, encoded string) (ok bool, needsRehash bool, err error)`. Formato PHC: `$argon2id$v=19$m=65536,t=3,p=2$<salt>$<hash>`, salt de 16 bytes y clave de 32 bytes. La comparación usa `subtle.ConstantTimeCompare`.
  - `auth.ValidatePasswordPolicy(pw string) error`. Exige ≥ 12 caracteres y rechaza contraseñas que sean solo dígitos o que contengan el correo.
  - `users.Service` con:
    - `Create(ctx, in users.CreateInput) (users.User, error)`
    - `Get(ctx, id uuid.UUID) (users.User, error)`
    - `GetByEmail(ctx, email string) (users.User, error)`
    - `List(ctx, q string, limit, offset int) ([]users.User, int, error)`
    - `SetActive(ctx, id uuid.UUID, active bool) error`
    - `SetPassword(ctx, id uuid.UUID, pw string) error`
  - `users.NormalizeEmail(s string) string`: `strings.ToLower(strings.TrimSpace(s))`.
  - Errores centinela: `users.ErrNotFound`, `users.ErrEmailTaken`.
- Tabla `users(id uuid pk default gen_random_uuid(), email citext unique not null, full_name text not null, password_hash text not null, active bool not null default true, totp_secret bytea null, totp_enabled bool not null default false, failed_logins int not null default 0, locked_until timestamptz null, created_at, updated_at)`.
- `User` no expone `password_hash` ni `totp_secret` en JSON; esos campos llevan `json:"-" audit:"-"`.

- [ ] **Step 1: Write the failing tests**
  - `TestAEAD_RoundTripAndTamper`: `Open(Seal(x)) == x`; cambiar un byte → error.
  - `TestHashPassword_VerifyAndRehash`: la contraseña correcta da `ok`; la incorrecta, `!ok`. Un hash con `m=19456,t=2,p=1` da `needsRehash == true`.
  - `TestPasswordPolicy`: `"corta"`, `"123456789012"` y una que contiene el correo fallan; `"Muebles-Barranquilla-76"` pasa.
  - `TestCreate_NormalizesEmailAndAudits`: `Create` con `"  Ana@Supellex.co "` guarda `ana@supellex.co` y deja un registro de auditoría `user.create` sin el hash.
  - `TestCreate_DuplicateEmail`: con el correo en otra capitalización → `ErrEmailTaken`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement** según las firmas anteriores, usando `argon2.IDKey`.
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: users with argon2id passwords and AES-GCM secret encryption`

---

### Task 5: Sesiones, login, logout y bloqueo por intentos

**Files:**
- Create: `internal/platform/db/migrations/00004_sessions.sql`, `internal/platform/auth/session.go`, `internal/platform/auth/login.go`, `internal/platform/auth/http.go`, `internal/platform/auth/queries.sql`
- Test: `internal/platform/auth/login_test.go`, `internal/platform/auth/http_test.go`

**Interfaces:**
- Consumes: `users.Service`, `auth.VerifyPassword`, `audit.Record`, `config.Config`.
- Produces:
  - `auth.Sessions` con:
    - `Create(ctx, userID uuid.UUID, ip, ua string, mfaPending bool) (token string, err error)`
    - `Lookup(ctx, token string) (auth.Session, error)`, que renueva `last_seen` y aplica los tiempos de expiración
    - `Revoke(ctx, token string) error`
    - `RevokeAllForUser(ctx, userID uuid.UUID) error`
  - El token es de 32 bytes aleatorios en base64url; en la BD solo se guarda su `sha256`.
  - Tabla `sessions(id uuid pk, token_hash bytea unique, user_id uuid fk, mfa_pending bool, created_at, last_seen_at, expires_at, ip inet, user_agent text)`.
  - `auth.Login(ctx, email, password, ip, ua string) (auth.LoginResult, error)`, con `LoginResult{Token string; MFARequired bool; User users.User}`. Errores: `auth.ErrInvalidCredentials` (el mismo para un correo inexistente y para una contraseña errada) y `auth.ErrLocked`.
  - Bloqueo: 5 fallos consecutivos → `locked_until = now()+15m`. Un éxito reinicia el contador. Con un correo inexistente igual se ejecuta un `VerifyPassword` contra un hash ficticio, para igualar el tiempo de respuesta.
  - `auth.Middleware(sessions) func(http.Handler) http.Handler`: lee la cookie `veta_session`, pone `auth.CurrentUser(ctx) (users.User, bool)` en el contexto y responde 401 si la sesión no es válida, si el usuario está inactivo o si `mfa_pending` (salvo en las rutas `/api/v1/auth/mfa/*`).
  - `auth.CSRFGuard`: para métodos distintos de GET, HEAD u OPTIONS exige que `Origin` coincida con `VETA_BASE_URL`; si no, responde 403.
  - Rutas:
    - `POST /api/v1/auth/login` → 200 `{"mfa_required":bool,"user":{...}}` y `Set-Cookie: veta_session=...; Path=/; HttpOnly; Secure; SameSite=Strict`.
    - `POST /api/v1/auth/logout` → 204.
    - `GET /api/v1/auth/me` → 200 o 401.
  - Cada login, fallo, bloqueo y logout se audita: `auth.login`, `auth.login_failed`, `auth.locked`, `auth.logout`.

- [ ] **Step 1: Write the failing tests**
  - `TestLogin_EmailNormalized`: `"  ANA@supellex.co"` con la contraseña correcta → éxito.
  - `TestLogin_UnknownEmailSameError`: el error es `ErrInvalidCredentials` tanto para un correo inexistente como para una contraseña mala.
  - `TestLogin_LockoutAfterFive`: 5 fallos y luego la contraseña correcta → `ErrLocked`. Con un reloj inyectado avanzado 16 min → éxito.
  - `TestSession_IdleAndAbsoluteExpiry`: con un reloj inyectado, 31 min sin uso → inválida; con actividad cada 10 min, a las 12 h 1 min → inválida.
  - `TestMiddleware_InactiveUserRejected`: después de `SetActive(false)`, la siguiente petición con la cookie da 401.
  - `TestHTTP_CookieFlags`: la cookie de login contiene `HttpOnly`, `Secure` y `SameSite=Strict`.
  - `TestCSRF_ForeignOriginRejected`: un `POST` con `Origin: https://evil.example` → 403.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement** con un reloj inyectable (`type Clock func() time.Time`) en `Sessions` y `Login`.
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: session auth with lockout, csrf origin guard and audited logins`

---

### Task 6: 2FA TOTP con códigos de recuperación

**Files:**
- Create: `internal/platform/db/migrations/00005_mfa.sql` (tabla `mfa_recovery_codes`, columna `users.totp_last_step bigint`), `internal/platform/auth/totp.go`, `internal/platform/auth/totp_http.go`
- Test: `internal/platform/auth/totp_test.go`

**Interfaces:**
- Consumes: `crypto.AEAD`, `users.Service`, `auth.Sessions`, `audit.Record`.
- Produces:
  - `auth.MFA` con:
    - `BeginEnroll(ctx, userID) (secretURI string, err error)`: el emisor es `Veta Supellex` y el secreto se guarda cifrado sin activar
    - `ConfirmEnroll(ctx, userID, code string) (recoveryCodes []string, err error)`: genera 10 códigos de 10 caracteres y guarda solo sus hashes Argon2id en `mfa_recovery_codes(user_id, code_hash, used_at)`
    - `Verify(ctx, sessionToken, code string) error`: acepta un TOTP (con ventana de ±1 paso de 30 s) o un código de recuperación no usado, y pone `mfa_pending=false`
    - `Disable(ctx, userID) error`
  - Un mismo código TOTP no se acepta dos veces: se guarda `users.totp_last_step`.
  - Rutas: `POST /api/v1/auth/mfa/enroll`, `POST /api/v1/auth/mfa/confirm`, `POST /api/v1/auth/mfa/verify`.
  - `Login` (de la Tarea 5) devuelve `MFARequired=true` y crea la sesión con `mfa_pending` cuando `totp_enabled`. La regla de "rol con `requires_mfa` sin enrolar" depende de los roles y se implementa en la Tarea 7. Esta tarea solo expone `auth.MFAEnrollmentGate(requires func(ctx, userID) (bool, error)) func(http.Handler) http.Handler`, que responde 403 `mfa_enrollment_required` fuera de `/api/v1/auth/*`.

- [ ] **Step 1: Write the failing tests**
  - `TestMFA_EnrollConfirmVerify`: un código generado con `totp.GenerateCode(secret, now)` confirma el enrolamiento; tras un login nuevo, `Verify` con el código actual deja la sesión utilizable.
  - `TestMFA_ReplayRejected`: el mismo código dos veces en la misma ventana → el segundo da error.
  - `TestMFA_RecoveryCodeSingleUse`: un código de recuperación funciona una vez; la segunda vez falla.
  - `TestMFAEnrollmentGate`: con `requires` devolviendo `true` y el usuario sin enrolar, un handler de prueba montado detrás del gate da 403 `mfa_enrollment_required`; `GET /api/v1/auth/me` pasa.
  - `TestMFA_SecretEncryptedAtRest`: la columna `totp_secret` no contiene el secreto en claro.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement** con `github.com/pquerna/otp/totp` (SHA1, 6 dígitos, período de 30 s, el estándar de las apps de autenticación).
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: totp two-factor auth with replay protection and recovery codes`

---

### Task 7: RBAC, administración de usuarios y roles, y arranque del primer administrador

**Files:**
- Create: `internal/platform/db/migrations/00006_rbac.sql`, `internal/platform/rbac/catalog.go`, `internal/platform/rbac/authorizer.go`, `internal/platform/rbac/service.go`, `internal/platform/rbac/http.go`, `internal/platform/users/http.go`, `cmd/veta/admin.go`
- Test: `internal/platform/rbac/authorizer_test.go`, `internal/platform/users/http_test.go`, `cmd/veta/admin_test.go`

**Interfaces:**
- Consumes: `auth.CurrentUser`, `users.Service`, `audit.Record`.
- Produces:
  - `rbac.Permission` (string) y el catálogo `rbac.All []rbac.PermissionDef{Key, Module, Label string}`.
  - Claves de la fase 0:
    - `sistema.usuarios.ver|crear|editar|desactivar`
    - `sistema.roles.ver|editar`
    - `sistema.auditoria.ver`
    - `core.sedes.ver|crear|editar`
    - `core.terceros.ver|crear|editar|exportar`
  - Las fases siguientes agregan claves aquí.
  - Tablas:
    - `roles(id, key text unique, name text, requires_mfa bool, system bool)`
    - `role_permissions(role_id, permission text)`
    - `user_roles(user_id, role_id, sede_id uuid null)`, donde `sede_id` nulo significa todas las sedes
  - Semilla con los 9 roles de las Global Constraints. Las claves son `gerencia`, `admin_sistema`, `asesor_comercial`, `disenador`, `contador`, `auxiliar_contable`, `produccion_bodega`, `compras` y `talento_humano`.
  - `requires_mfa=true` para `gerencia`, `admin_sistema`, `contador`, `auxiliar_contable` y `talento_humano`.
  - `admin_sistema` tiene todos los permisos.
  - `rbac.Authorizer.Can(ctx, userID uuid.UUID, p rbac.Permission, sedeID *uuid.UUID) (bool, error)`: consulta la BD en cada petición, sin caché.
  - `rbac.Require(p rbac.Permission) func(http.Handler) http.Handler`: 403 `{"error":{"code":"forbidden"}}`.
  - `GET /api/v1/auth/me` incluye `"permissions":[...]` y `"sedes":[...]`, para que la SPA filtre el menú.
  - Rutas de usuarios: `GET|POST /api/v1/users`, `GET|PATCH /api/v1/users/{id}`, `POST /api/v1/users/{id}/roles` y `POST /api/v1/users/{id}/reset-mfa`.
  - Rutas de roles: `GET /api/v1/roles` y `PUT /api/v1/roles/{id}/permissions` (sobre roles con `system=false`, o los de sistema salvo `admin_sistema`).
  - Desactivar un usuario o cambiar sus roles revoca todas sus sesiones (`Sessions.RevokeAllForUser`).
  - Guarda `rbac.ErrLastAdmin`: no se puede desactivar ni quitar `admin_sistema` al último usuario activo con ese rol.
  - CLI: `veta admin create-user --email E --name N --role admin_sistema` pide la contraseña por stdin sin eco (`golang.org/x/term`) y la auditoría registra al actor `cli`.

- [ ] **Step 1: Write the failing tests**
  - `TestCan_SedeScoped`: un asesor con `sede_id=BAQ` puede `core.terceros.ver` para BAQ, pero no para BOG.
  - `TestCan_PermissionRemovedTakesEffectImmediately`: después de `PUT` de permisos sin `core.terceros.ver`, la siguiente petición da 403.
  - `TestRoleChange_RevokesSessions`: un cambio de roles invalida la cookie existente (401).
  - `TestLastAdminGuard`: desactivar al único `admin_sistema` → 409 con el código `last_admin`.
  - `TestUsersAPI_RequiresPermission`: sin `sistema.usuarios.crear` → 403; con el permiso → 201 y un registro de auditoría `user.create`.
  - `TestMFA_RequiredRoleForcesEnrollment`: con el gate conectado a `rbac` (`requires_mfa` de los roles del usuario), un `contador` sin enrolar recibe 403 `mfa_enrollment_required` en `GET /api/v1/users`.
  - `TestAdminCreateUser_CLI`: crear un usuario con contraseña por stdin lo deja con el rol `admin_sistema`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement** según las firmas anteriores.
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: rbac with sede scope, user/role admin api and bootstrap cli`

---

### Task 8: Sedes

**Files:**
- Create: `internal/platform/db/migrations/00007_sedes.sql`, `internal/core/sedes/service.go`, `internal/core/sedes/http.go`, `internal/core/sedes/queries.sql`
- Test: `internal/core/sedes/service_test.go`

**Interfaces:**
- Consumes: `rbac.Require`, `audit.Record`.
- Produces:
  - Tabla `sedes(id uuid pk, code text unique check (code ~ '^[A-Z]{3}$'), name text, municipio_dane char(5), address text, phone text, active bool default true)`, con semilla `BAQ` y `BOG` (Global Constraints) y teléfonos `+573006553144` y `+573245180861`.
  - `sedes.Service`: `List(ctx, includeInactive bool)`, `Get(ctx, id)`, `Create(ctx, in)` y `Update(ctx, id, in)`.
  - Rutas `GET|POST /api/v1/sedes` y `GET|PATCH /api/v1/sedes/{id}`, con los permisos `core.sedes.*`.
  - La FK `user_roles.sede_id → sedes.id` se agrega en esta migración.

- [ ] **Step 1: Write the failing tests**
  - `TestSeed`: `List` devuelve `BAQ` y `BOG` con los municipios `08001` y `11001`.
  - `TestCreate_InvalidCode`: un código `"barr"` → error de validación `code`.
  - `TestUpdate_Audited`: un cambio de dirección deja un registro de auditoría con `before.address` y `after.address`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: sedes with seeded Barranquilla and Bogota`

---

### Task 9: Terceros (maestro único)

**Files:**
- Create: `internal/platform/db/migrations/00008_terceros.sql`, `internal/core/terceros/document.go`, `internal/core/terceros/service.go`, `internal/core/terceros/http.go`, `internal/core/terceros/queries.sql`
- Test: `internal/core/terceros/document_test.go`, `internal/core/terceros/service_test.go`

**Interfaces:**
- Consumes: `rbac.Require`, `audit.Record`.
- Produces:
  - `terceros.DocType`, con los códigos DIAN de tipo de documento: `"11"` registro civil, `"12"` tarjeta de identidad, `"13"` cédula de ciudadanía, `"21"` tarjeta de extranjería, `"22"` cédula de extranjería, `"31"` NIT, `"41"` pasaporte, `"42"` documento de identificación extranjero, `"47"` PEP, `"48"` PPT, `"50"` NIT de otro país. **[Implementador: verificar la lista contra el anexo técnico DIAN vigente y ajustarla si cambió.]**
  - `terceros.NormalizeNumber(s string) string`: deja solo los dígitos para los tipos numéricos y quita espacios y puntos en los alfanuméricos (`41`, `42`, `50`). Si el texto trae un DV tras un guion (`800.197.268-4`), lo separa.
  - `terceros.SplitDV(s string) (number string, dv *int)`.
  - `terceros.ComputeDV(number string) int`: módulo 11 DIAN con pesos `3,7,13,17,19,23,29,37,41,43,47,53,59,67,71` aplicados de derecha a izquierda; `r = suma % 11`; DV = `r` si `r < 2`, si no `11 - r`.
  - Tabla `terceros(id uuid pk, doc_type text, doc_number text, dv smallint null, person_type text check in ('natural','juridica'), first_name, middle_name, last_name, second_last_name, business_name text, trade_name text, tax_responsibilities text[] (ej. 'O-13','O-15','O-23','O-47','R-99-PN'), tax_regime text, municipio_dane char(5), address, email citext, invoice_email citext, phone, mobile, is_customer bool, is_supplier bool, is_employee bool, active bool, created_at, updated_at, unique(doc_type, doc_number))`.
  - Índice de búsqueda con `pg_trgm` sobre el nombre y el número; la extensión se crea en esta migración.
  - `terceros.Service`:
    - `Create(ctx, in)`: normaliza el número, calcula el DV para `31`, y si viene un DV escrito que no coincide devuelve `ErrDVMismatch`
    - `Update(ctx, id, in)` y `Get(ctx, id)`
    - `Search(ctx, q string, filter{Customer,Supplier,Employee *bool}, limit, offset)`
    - `ExportCSV(ctx, w io.Writer, filter) error`
  - `DisplayName()`: razón social si es jurídica; si es natural, nombres y apellidos.
  - Errores: `ErrDuplicate` (409) y `ErrDVMismatch` (422).
  - Rutas `GET|POST /api/v1/terceros`, `GET|PATCH /api/v1/terceros/{id}` y `GET /api/v1/terceros/export.csv`, con los permisos `core.terceros.*`. La búsqueda acepta `q` por nombre o número.

- [ ] **Step 1: Write the failing tests**
  - `TestComputeDV`: `800197268`→`4` (NIT de la DIAN, valor público), `900000002`→`1` y `900000009`→`0` (casos borde del algoritmo).
  - `TestNormalizeNumber`: `"800.197.268-4"`, `"800197268"` y `"NIT 800197268"` dan el número `800197268`; el primero además trae el DV `4`.
  - `TestCreate_DuplicateAcrossFormats`: crear `"800.197.268-4"` y después `"800197268"` → `ErrDuplicate`.
  - `TestCreate_DVMismatch`: `"800197268-5"` → `ErrDVMismatch`.
  - `TestSearch_ByNameAndNumber`: `q="Mueb"` encuentra "Muebles de Prueba SAS" y `q="80019"` encuentra por número.
  - `TestExportCSV_RequiresPermission`: sin `core.terceros.exportar` → 403.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat: terceros master with DIAN check digit and normalized documents`

---

### Task 10: SPA de marca (opción A) embebida en el binario

**Files:**
- Create: `web/package.json`, `web/vite.config.ts`, `web/tsconfig.json`, `web/index.html`, `web/src/styles.css`, `web/src/main.tsx`, `web/src/api.ts`, `web/src/auth/LoginPage.tsx`, `web/src/auth/MfaPage.tsx`, `web/src/layout/AppShell.tsx`, `web/src/layout/nav.ts`, `web/src/pages/Dashboard.tsx`, `web/src/pages/UsersPage.tsx`, `web/src/pages/RolesPage.tsx`, `web/src/pages/SedesPage.tsx`, `web/src/pages/TercerosPage.tsx`, `web/src/pages/AuditPage.tsx`, `internal/web/web.go`
- Test: `web/src/layout/nav.test.ts`, `web/src/auth/LoginPage.test.tsx`, `internal/web/web_test.go`

**Interfaces:**
- Consumes: todas las rutas `/api/v1/*` anteriores y `GET /api/v1/auth/me` (con `permissions`).
- Produces:
  - `web/src/styles.css`: `@import "tailwindcss";` más un bloque `@theme` con los tokens **exactos** de las Global Constraints, como `--color-brand-50 … --color-brand-800`, `--color-brand`, `--color-light`, `--color-muted` y `--color-dark`, y las fuentes `--font-serif: "Playfair", serif` y `--font-sans: "Poppins", sans-serif`. Las fuentes se importan desde `@fontsource/playfair` y `@fontsource/poppins` (pesos 400, 500 y 600).
  - `nav.ts` define `NAV: NavGroup[]`: `{label, items:[{label, path, permission, enabled}]}`, con los grupos de la spec 11 (Comercial, Operación, Finanzas, Sistema) y además "Panel principal".
  - Los módulos de fases futuras se declaran con `enabled:false` y **no se muestran**. En la fase 0 quedan visibles: Panel principal, Sistema › Usuarios y roles, Sistema › Bitácora, y Configuración › Sedes y Terceros. Terceros va en el grupo Comercial con la etiqueta "Terceros".
  - `visibleNav(nav: NavGroup[], permissions: string[]): NavGroup[]` elimina los ítems sin permiso o desactivados y los grupos que queden vacíos.
  - `AppShell` replica el mockup aprobado (https://claude.ai/artifact/4dEJcGkwwfU4ATs7PWgBPZ, artboard A):
    - Barra lateral negra, de 248 a 280 px, con el logotipo "SUPELLEX" en Playfair (espaciado 0.18em) y "HOME · PORTAL"; el ítem activo va en `bg-brand` con texto blanco.
    - Contenido sobre `#f1efee` con tarjetas blancas de radio 8 px.
    - Encabezado con búsqueda, selector de sede (desde `me.sedes`) y avatar con iniciales.
    - En pantallas < 768 px la barra lateral se apila arriba.
  - `Dashboard`: en la fase 0 muestra solo el saludo, la fecha y accesos rápidos según permisos; no muestra indicadores inventados.
  - Las páginas de administración tienen tablas paginadas (`<table>` semántico) y formularios con `<label>`. Los errores de la API (`error.message`) se muestran en español. El 401 redirige a `/login` y `mfa_enrollment_required` a `/mfa/enroll`.
  - `internal/web.Handler() http.Handler` sirve `web/dist` embebido (`//go:embed all:dist`) con fallback a `index.html` para rutas no-API. `/api/*` nunca cae en el fallback (responde 404 JSON). Los assets con hash llevan `Cache-Control: public, max-age=31536000, immutable`. Cabeceras de seguridad: `Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff` y `Referrer-Policy: same-origin`.

- [ ] **Step 1: Write the failing tests**
  - `nav.test.ts › hides items without permission and empty groups`: con solo `["core.sedes.ver"]` queda un único grupo con "Sedes".
  - `nav.test.ts › never shows disabled future modules`: aun con todos los permisos, "Contabilidad" no aparece.
  - `LoginPage.test.tsx › shows MFA step when mfa_required`: al simular `{mfa_required:true}` navega a `/mfa`.
  - `web_test.go › TestSPAFallback`: `GET /usuarios` → 200 con `index.html`; `GET /api/v1/nope` → 404 JSON; `GET /` lleva la cabecera CSP.
- [ ] **Step 2:** Run `cd web && npm test` y `go test ./internal/web/...` → FAIL.
- [ ] **Step 3: Implement** las páginas y los componentes. El `Makefile` compila `web` antes de `build` (`npm ci && npm run build` → `internal/web/dist`).
- [ ] **Step 4:** Run `cd web && npm test && npm run build && cd .. && go test ./internal/web/...` → PASS. Verificación manual: `make run` con un usuario creado por la CLI: login → enrolamiento 2FA → menú filtrado por rol.
- [ ] **Step 5: Commit** `feat: branded SPA shell (option A) embedded in the go binary`

---

### Task 11: Despliegue en Proxmox con respaldos verificables

**Files:**
- Create: `deploy/Dockerfile`, `deploy/docker-compose.yml`, `deploy/Caddyfile`, `deploy/postgres/Dockerfile`, `deploy/postgres/pgbackrest.conf`, `deploy/postgres/postgresql.conf`, `deploy/scripts/backup.sh`, `deploy/scripts/restore-test.sh`, `deploy/scripts/upgrade.sh`, `deploy/systemd/veta-backup.service`, `deploy/systemd/veta-backup.timer`, `docs/ops/despliegue-proxmox.md`
- Test: `deploy/scripts/restore-test.sh` (es la prueba), job `deploy-smoke` en `.github/workflows/ci.yml`

**Interfaces:**
- Consumes: el binario `veta` con `serve`, `migrate` y `admin`.
- Produces:
  - `deploy/Dockerfile`: multi-etapa `node:22` (build web) → `golang:1.27` (`CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$VERSION"`) → `gcr.io/distroless/static-debian12:nonroot`. Corre como `nonroot` en el puerto 8080 y expone `HEALTHCHECK` vía `veta healthcheck`; agrega ese subcomando, que hace `GET` a `/healthz` local.
  - `docker-compose.yml`, con servicios:
    - `db`: imagen propia `postgres:18` + `pgbackrest`, con volúmenes `pgdata` y `pgbackrest-repo`, sin puerto publicado.
    - `veta`: `depends_on: db (healthy)` y `command: serve`; antes de `serve`, un servicio `migrate` de una sola ejecución corre `veta migrate up`.
    - `caddy`: TLS interno (`tls internal`), con el puerto 443 publicado solo en la IP de la interfaz LAN o Tailscale, vía la variable `VETA_BIND_IP`.
  - `postgresql.conf`: `archive_mode=on`, `archive_command='pgbackrest --stanza=veta archive-push %p'`, `wal_level=replica`.
  - `backup.sh full|diff` ejecuta `pgbackrest backup --type=…` dentro de `db` y luego `pgbackrest verify`. El timer de systemd corre `full` el domingo a las 02:00 y `diff` los demás días a las 02:00, antes del vzdump nocturno del PBS (que se programa en el runbook a las 03:00).
  - `restore-test.sh` levanta un contenedor PostgreSQL temporal y restaura el último respaldo (`pgbackrest restore --type=time` si recibe `--target`). Verifica que `SELECT count(*) FROM users` y `SELECT count(*) FROM audit_log` sean > 0, imprime `RESTORE OK` y destruye el contenedor. Sale con código ≠ 0 ante cualquier fallo.
  - `upgrade.sh <version>`: respaldo `full` previo, `docker compose pull`, `migrate up`, `up -d` y health check. Si algo falla, vuelve a la imagen anterior (guardada en `.previous-version`) y lo informa. Las migraciones de la fase 0 tienen `Down`, pero el rollback de datos se hace restaurando el respaldo previo, no con `down`.
  - `docs/ops/despliegue-proxmox.md`, con objetivo, requisitos, pasos numerados, comandos verificables, solución de problemas y rollback:
    1. Crear la VM con `qm create` (4 vCPU, 8 GB, disco de 100 GB en NVMe/ZFS con `discard=on`, `cpu host`, agente QEMU activo).
    2. Instalar Ubuntu Server LTS con usuario sin root, solo SSH por llave y `unattended-upgrades`.
    3. Firewall de Proxmox en la VM: denegar todo lo entrante salvo 443 y 22 desde la subred de Tailscale o LAN.
    4. Instalar Docker y Tailscale.
    5. Copiar `.env` (permisos 600) y ejecutar `docker compose up -d`.
    6. Crear el primer administrador con `veta admin create-user`.
    7. Crear el job `vzdump` de la VM al PBS en modo `snapshot`, diario a las 03:00, con la verificación posterior activada y retención `keep-daily=7,keep-weekly=4,keep-monthly=6`.
    8. Sincronizar PBS→PBS en otra sede (sync job) para la copia fuera del sitio.
    9. Probar la restauración trimestralmente con `restore-test.sh` y documentar el resultado.
    10. Sección de restauración completa: restaurar la VM desde el PBS (`qmrestore`) y restaurar PostgreSQL a un punto en el tiempo con pgBackRest.

- [ ] **Step 1: Write the failing check:** agrega a CI el job `deploy-smoke`. Este hace `docker compose -f deploy/docker-compose.yml up -d --build` con un `.env` de prueba, crea un admin por la CLI, llama `curl -k https://localhost/healthz`, corre `backup.sh full` y luego `restore-test.sh`. Debe imprimir `RESTORE OK`.
- [ ] **Step 2:** Run localmente `make smoke` (que envuelve lo anterior) → FAIL (los archivos no existen).
- [ ] **Step 3: Implement** los archivos de `deploy/` y el runbook. Los scripts deben pasar `shellcheck` y llevar `set -euo pipefail`; además, chequeos previos de que exista `docker`, `.env` y la variable `VETA_BIND_IP`.
- [ ] **Step 4:** Run `make smoke` → imprime `RESTORE OK` y sale con 0. Run `shellcheck deploy/scripts/*.sh` → sin hallazgos.
- [ ] **Step 5: Commit** `feat: docker compose deployment for proxmox with pgbackrest PITR and restore test`

---

## Fuera de esta fase (para no perderlo)
- Notificaciones dentro del portal y por correo (spec 6.1): se agregan en la fase 2, cuando existan aprobaciones y eventos de negocio que notificar.
- Bodegas, numeraciones y resoluciones DIAN: llegan con las fases 1 y 4.
- `veta-public` y Wompi: fase 1b.
- Modo oscuro: posterior.
