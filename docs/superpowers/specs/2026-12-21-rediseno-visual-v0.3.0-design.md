# Rediseño visual de Veta (v0.3.0): vidrio, movimiento y cargas con la marca

Fecha: 2026-12-21 · Estado: aprobado («tome las mejores decisiones y continúe»)

## 1. Intención y porqué

El administrador quiere estandarizar de forma definitiva el diseño de Veta antes de seguir con más módulos:

- estilo de vidrio (*glass*) actual;
- animaciones elegantes, suaves y limpias;
- animaciones de carga, espera y actualización con el logo de Supellex;
- barra lateral plegable, no fija;
- la distribución de SIGEBOS (portal del mismo autor, v1.44.0) como referencia.

Debe conservar la tipografía (Playfair + Poppins) y la paleta de Supellex.

Los módulos nuevos (mesa de ayuda, inventario tecnológico, cronograma TIC, servidores TIC, panel gerencial, atención al cliente, comunicaciones, gestión TIC y cuenta) quedan para la v0.4.0 y siguientes, con la opción A: adaptados a una empresa privada. Esta versión solo deja el menú listo para recibirlos.

## 2. Metas, no-metas y anti-metas

**Metas**

- Un sistema visual con tokens semánticos que sirva a todas las pantallas actuales y futuras: claro, oscuro, transparencia reducida, más contraste y movimiento reducido.
- Una barra lateral plegable:
  - en escritorio, expandida o en riel de íconos, y recuerda la elección;
  - en celular y tableta, un cajón con velo.
- Indicadores de carga con la marca: arranque, esperas, actualizaciones en segundo plano y esqueletos de tablas.
- La distribución de SIGEBOS en la cabecera (barra de vidrio con menú de cuenta), los grupos del menú y el patrón de pantalla.

**No-metas**

- Funcionalidad nueva de negocio.
- Cambios en la API.
- Los módulos de la v0.4.0 en adelante.

**Anti-metas**

- Vidrio que reste legibilidad: el texto de las tablas siempre va sobre una superficie casi opaca.
- Animaciones que retrasen el trabajo: ninguna espera artificial, ni animación en acciones frecuentes o de teclado.
- Romper la CSP (`style-src 'self'`): no hay atributos `style`.
- Bajar el contraste AA.

## 3. Restricciones

- React 19, Tailwind 4 y Vite 8. Sin librerías de animación: solo CSS. Única dependencia nueva: `lucide-react` (ISC), con íconos SVG que entran solo si se usan.
- No hay logo vectorial de Supellex en el proyecto. La marca es el logotipo tipográfico «SUPELLEX» en Playfair con espaciado amplio, y es lo que se anima. Si más adelante llega el SVG oficial, se reemplaza el componente `LogoMark` sin tocar a quien lo use.
- Las pruebas existentes (60 de web) deben seguir pasando: los textos «Cargando…» se conservan como texto para lectores de pantalla.

## 4. Enfoques considerados

| Enfoque | Ventajas | Costos |
|---|---|---|
| **A. Tokens semánticos propios + reglas de SIGEBOS (elegido)** | Reutiliza un sistema ya probado en producción (niveles de vidrio, curvas, duraciones y modos), con colores y fuentes Supellex; solo CSS, cero peso extra | Hay que migrar las clases de color directas (`bg-white`, `text-dark`…) a tokens |
| B. Librería de componentes (shadcn / Radix) | Componentes completos | Reescribir todas las pantallas; estilos inline o librerías de animación que chocan con la CSP; más peso |
| C. Solo maquillaje (vidrio en tarjetas, sin tokens) | Rápido | No soporta modo oscuro ni modos de accesibilidad; cada módulo nuevo repetiría colores a mano |

## 5. Sistema visual

### 5.1 Tokens (en `styles.css`, como variables que cambian por tema)

| Token | Claro | Oscuro | Uso |
|---|---|---|---|
| `bg` | `#f1efee` + atmósfera | `#0f0c0a` + atmósfera | Fondo detrás del vidrio |
| `surface` | `#ffffff` | `#1d1813` | Campos, menús en modo sólido |
| `surface-2` | `#f6f4f2` | `#251f19` | Cabecera de tabla, esqueletos |
| `ink` | `#1c1815` | `#ece9e5` | Texto principal |
| `title` | `#000000` | `#E2E0DC` | Títulos (Playfair) |
| `sub` | `#5b5550` | `#b3b3b3` | Texto de apoyo (AA en ambos) |
| `line` | tinta 10 % | blanco 9 % | Separadores |
| `field` | `#d8cdc4` | blanco 16 % | Borde de campos |
| `brand` | `#77614f` | `#77614f` | Botón principal, ítem activo |
| `brand-ink` | `#77614f` | `#c0ae9f` | Enlaces y texto de marca |
| `danger` / `ok` | `#a1281c` / `#1f6b3a` | `#ff8a7a` / `#7fd39a` | Estados, siempre con texto |

La escala de marca 50…800, «claro» `#E2E0DC` y «oscuro» `#000` se conservan tal cual.

### 5.2 Vidrio (receta de SIGEBOS v1.36 con la paleta Supellex)

| Nivel | Clase | Opacidad claro / oscuro | Desenfoque | Dónde |
|---|---|---|---|---|
| 1 · Superficie | `glass-1` | 72 % / 70 % | ninguno (fondo liso) | Tarjetas y contenedores |
| 2 · Elevado | `glass-2` | 70 % / 66 % | 20 px | Cabecera pegajosa |
| 3 · Flotante | `glass-3` | 84 % / 82 % | 24 px | Menús, cajón, avisos |
| Lateral | `glass-nav` | marca 800 al 90 % | 20 px | Barra lateral oscura (identidad Supellex) |

Reglas:

- Un solo filo de 1 px semitransparente, un reflejo superior y una sombra corta y difusa.
- Nunca más de tres capas desenfocadas a la vez, y el desenfoque nunca se anima.
- Sin vidrio en filas, ítems de lista ni chips.
- Atmósfera fija: dos manchas muy suaves de la escala de marca (50 arriba a la izquierda, 100 arriba a la derecha) que no se repintan al desplazar.

**Respaldo:** si el navegador no soporta `backdrop-filter`, o la persona pide transparencia reducida o más contraste, todo pasa a superficie sólida.

### 5.3 Movimiento

- Solo `transform` y `opacity`, más color y fondo en hover, que es barato. Nunca `transition: all` ni curvas `ease-in`.
  - **Excepción:** el ancho de la barra lateral al plegarse, un solo elemento y 280 ms.
- Curvas:
  - `--ease-out: cubic-bezier(.23,1,.32,1)` para entrar y abrir;
  - `--ease-in-out: cubic-bezier(.77,0,.175,1)` para moverse en pantalla.
- Duraciones:

  | Interacción | Duración |
  |---|---|
  | Presionar | 120 ms |
  | Hover y tooltip | 160 ms |
  | Menú | 200 ms |
  | Página | 280 ms |
  | Cajón | 340 ms |
  | Toda salida | 150 ms |

- **Al presionar:** `scale(.97)`.
- **Entrada de página:** al cambiar de ruta, el contenido entra con un fundido y sube 8 px. Los bloques directos aparecen en cascada, con 40 ms entre uno y otro y un máximo de 6 escalones.
- **Movimiento reducido** (`prefers-reduced-motion`): sin traslados ni escalas; se conservan los fundidos cortos y el logo queda quieto.

## 6. Cargas con la marca

| Situación | Animación | Componente |
|---|---|---|
| Arranque y pantallas completas (sesión, producto) | El trazo de «SUPELLEX» se dibuja letra a letra (1,2 s), se rellena y luego «respira» (opacidad 1 → 0,55, 1,8 s, en bucle) mientras siga la espera. Debajo, «Cargando…» | `LogoLoader` (`role="status"`) |
| Esperas dentro de una tarjeta (listas, tablas) | Esqueleto de filas con barrido suave (el brillo se mueve con `transform`), más el texto oculto «Cargando…» | `Skeleton` |
| Botón ocupado (guardar, enviar) | La «S» de Playfair en un círculo que respira; el botón queda bloqueado con `aria-busy` | `Button busy` |
| Actualizaciones en segundo plano (cualquier petición a la API) | Línea fina con degradado de marca arriba de la ventana; aparece solo si la petición tarda más de 150 ms y se completa con un fundido | `TopProgress`, alimentado por un contador de peticiones en `api.ts` |

Con movimiento reducido, el logo se muestra completo y quieto y el esqueleto no barre.

## 7. Distribución (tomada de SIGEBOS)

### 7.1 Cabecera

Barra de vidrio nivel 2, pegajosa, de 64 px, con:

- botón de menú (pliega la lateral en escritorio y abre el cajón en celular);
- búsqueda global;
- selector de sede;
- ficha de la persona (iniciales y nombre), que abre un menú con: Mi cuenta (cambiar contraseña), Tema (sistema, claro u oscuro) y Cerrar sesión.

### 7.2 Barra lateral

| | Escritorio (≥ 1024 px) | Celular y tableta |
|---|---|---|
| Comportamiento | Columna de vidrio oscuro. Expandida (264 px) o en riel (76 px, solo íconos, con tooltip al pasar o enfocar). La elección queda en `localStorage` (`veta.nav`) | Cajón de vidrio que entra desde la izquierda sobre un velo |
| Cierre | — | Escape, clic en el velo o al navegar. El foco vuelve al botón que lo abrió |
| Marcado del activo | `aria-current="page"` | `aria-current="page"` |

Grupos con título, como SIGEBOS: Comercial, Operación, Finanzas, Sistema y Configuración.

**Ítem activo:** fondo de marca, con un indicador que se desliza entre ítems.

En `nav.ts` quedan declarados, deshabilitados, los módulos de la v0.4.0 en adelante (opción A):

- Mesa de ayuda;
- Inventario tecnológico;
- Cronograma TIC;
- Servidores TIC;
- Panel gerencial;
- Atención al cliente;
- Comunicaciones.

«Sistema» pasa a llamarse **Gestión TIC**, como en SIGEBOS, y conserva Usuarios y roles, Bitácora e Integraciones.

### 7.3 Patrón de pantalla

Encabezado (antetítulo, título, texto y acciones; una sola acción principal), cifras, pestañas, filtros, lista y paginación.

**Pie:** «Veta v0.3.0 · Supellex Home».

### 7.4 Ingreso

Panel de marca de vidrio oscuro con el logotipo animado y tarjeta de vidrio con el formulario sobre la atmósfera. En celular, la marca va arriba y el formulario primero.

## 8. Accesibilidad

- WCAG 2.1 AA en claro y oscuro.
- Foco visible: anillo de 2 px.
- Objetivos táctiles de 44 px.
- La barra lateral se puede usar entera con teclado:
  - el botón de plegar lleva `aria-expanded` y `aria-controls`;
  - en el riel, los nombres de los módulos siguen accesibles con `aria-label` y tooltip.
- El cajón se cierra con Escape.
- Los indicadores de carga anuncian «Cargando…» una sola vez (`role="status"`).

## 9. Pruebas

**Vitest**

- La lateral se pliega y se despliega, y recuerda el estado.
- El cajón móvil se abre y se cierra con Escape y devuelve el foco.
- Menú de cuenta y cambio de tema (persiste y fija `data-theme`).
- `LogoLoader`, `Skeleton` y `Button busy` anuncian la carga.
- `TopProgress` aparece con una petición lenta y no con una rápida.
- Una prueba lee `styles.css` y falla si hay `transition: all`, curvas `ease-in`, desenfoques fuera de 12–24 px o `backdrop-filter` animado.

**Navegador:** capturas con Chromium (Playwright) en 390 y 1440 px, claro y oscuro, para revisar el resultado.

## 10. Lo que queda para el constructor

- El valor exacto de las sombras y de los degradados de la atmósfera, dentro de la paleta.
- La forma de los esqueletos por pantalla.
- La elección de cada ícono de `lucide-react` por módulo.
