# Rediseño visual v0.3.0 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Glass visual system, elegant motion, brand loaders and a collapsible sidebar with SIGEBOS's layout, keeping Supellex fonts and colors.

**Architecture:** Semantic CSS variables in `web/src/styles.css` switch by `data-theme`, mapped into Tailwind 4 `@theme` so pages use `bg-surface`, `text-title`, and similar utilities. Glass and motion are plain CSS classes. Layout state (sidebar mode, drawer, theme) lives in small hooks persisted to `localStorage`. The API client exposes an in-flight counter for the top progress bar.

**Tech Stack:** React 19, react-router 8, Tailwind 4, Vitest 5 + Testing Library, `lucide-react` 1.94.0 (ISC, the only new dependency).

**Spec:** `docs/superpowers/specs/2026-12-21-rediseno-visual-v0.3.0-design.md`

## Global Constraints

- CSP `style-src 'self'`: no `style` attributes anywhere. Dynamic values go in classes or `data-*` attributes.
- Fonts and palette unchanged: Playfair (titles), Poppins (UI); brand `#77614f`, scale 50 `#d8cdc4` … 800 `#15110e`, light `#E2E0DC`, soft `#f1efee`.
- Motion: only `transform`/`opacity` (plus color/background on hover). The sidebar width is the one exception, at 280 ms.
  - Curves: `--ease-out: cubic-bezier(.23,1,.32,1)`, `--ease-in-out: cubic-bezier(.77,0,.175,1)`. Never `transition: all`, never `ease-in`.
  - Durations: 120 (press), 160 (hover), 200 (menu), 280 (page), 340 (drawer), 150 (every exit) ms.
- Glass levels:
  - `glass-1`: 72 %/70 %, no blur.
  - `glass-2`: 70 %/66 %, 20 px.
  - `glass-3`: 84 %/82 %, 24 px.
  - `glass-nav`: brand-800 at 90 %, 20 px.
  - Blur always 12–24 px and never animated. Solid fallback for no `backdrop-filter`, `prefers-reduced-transparency` and `prefers-contrast: more`.
- `prefers-reduced-motion`: no translate/scale, logo static, skeleton static.
- Storage keys: `veta.nav` (`expanded`|`rail`), `veta.theme` (`system`|`light`|`dark`).
- Breakpoint: desktop sidebar at ≥ 1024 px (`lg`); below it, drawer.
- Loading copy stays «Cargando…» (existing tests query it).
- AA contrast in both themes; 44 px targets.

## Review Focus

- **Theme `system` while the OS switches dark ↔ light:** the page follows without reload. Covered: `useTheme` test with a `matchMedia` change event.
- **Corrupt `localStorage` values for `veta.nav` / `veta.theme`:** fall back to the defaults (`expanded`, `system`) without crashing. Covered in the Tasks 2 and 5 tests.
- **Fast requests (< 150 ms):** the progress bar never flashes. Overlapping requests keep it visible until the last one ends. Covered in Task 4.
- **Drawer open while navigating:** it closes on route change and focus returns to the menu button. Covered in Task 5.
- **Rail mode with keyboard only:** every item keeps an accessible name, and its tooltip shows on focus, not only on hover. Covered in Task 5 (`getByRole('link', {name})` in rail mode).

---

### Task 1: Tokens, glass, motion CSS and the CSS rules test

**Files:**
- Modify: `web/src/styles.css`
- Modify: `web/index.html` (`<meta name="color-scheme" content="light dark">`; drop the body classes, which `styles.css` now sets)
- Test: `web/src/styles.test.ts`

**Interfaces:**
- Produces:
  - Tailwind colors `surface`, `surface-2`, `ink`, `title`, `sub`, `line`, `field`, `brand-ink`, `danger`, `ok` (variables switched by `html[data-theme=dark]`).
  - Classes: `glass-1`, `glass-2`, `glass-3`, `glass-nav`, `atmosphere`, `enter-page`, `stagger`, `press`, `skeleton`, `logo-draw`, `logo-breathe`, `progress-bar`.
  - CSS variables `--ease-out` and `--ease-in-out`.

- [ ] **Step 1: Write the failing test** `styles.test.ts`. It reads `styles.css` with `fs` and asserts:
  - no `/transition:\s*all/`;
  - no `/\bease-in\b(?!-out)/`;
  - every `blur\((\d+)px\)` is between 12 and 24;
  - no `transition` line mentions `backdrop-filter`;
  - it contains `.glass-1`, `.glass-2`, `.glass-3`, `.glass-nav` and `prefers-reduced-motion`, `prefers-reduced-transparency`, `prefers-contrast: more`, `@supports not (backdrop-filter`.
- [ ] **Step 2:** Run `cd web && npx vitest run src/styles.test.ts`. Expected: FAIL (the glass classes are missing).
- [ ] **Step 3:** Write the tokens, both themes, the atmosphere, the glass levels with fallbacks, the motion keyframes (`page-in`, `logo-stroke`, `logo-fill`, `breathe`, `shimmer`, `progress`) and the reduced-motion overrides, all per the spec §5–6.
- [ ] **Step 4:** Run the whole web suite. Expected: PASS.
- [ ] **Step 5:** Commit `feat(web): glass tokens and motion system`.

### Task 2: Theme

**Files:**
- Create: `web/src/layout/theme.ts`
- Test: `web/src/layout/theme.test.tsx`

**Interfaces:**
- Produces:
  - `type ThemeChoice = 'system' | 'light' | 'dark'`.
  - `useTheme(): { choice: ThemeChoice; resolved: 'light' | 'dark'; setChoice(c: ThemeChoice): void }`. It sets `document.documentElement.dataset.theme = resolved` and persists `veta.theme`.
  - `applyStoredTheme(): void`, called in `main.tsx` before render to avoid a flash.

- [ ] **Step 1: Tests:**
  - `setChoice('dark')` sets `data-theme="dark"` and stores it.
  - A stored `'bogus'` resolves to `system`.
  - With `system`, firing the `matchMedia('(prefers-color-scheme: dark)')` change event to `matches=true` flips to `dark`.
- [ ] **Step 2:** Run. Expected: FAIL (module missing).
- [ ] **Step 3:** Implement with `matchMedia` and `addEventListener('change')`.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit `feat(web): light/dark/system theme`.

### Task 3: Brand loaders

**Files:**
- Create: `web/src/components/Loaders.tsx` (`LogoMark`, `LogoLoader`, `Skeleton`)
- Modify: `web/src/components/ui.tsx` (`Button` gets `busy?: boolean`; `Card` uses `glass-1`; `Empty` unchanged)
- Modify: `web/src/App.tsx` (`Loading` → `<LogoLoader full />`) and every page showing «Cargando…»:
  - table and list waits → `<Skeleton rows={n} />`;
  - full-page waits (`ProductPage`) → `<LogoLoader />`.
- Test: `web/src/components/Loaders.test.tsx`

**Interfaces:**
- Produces:
  - `LogoMark({ className?, animate?: boolean })`: SVG `<text>` «SUPELLEX» (Playfair, `letter-spacing` 0.18em) with `aria-hidden`.
  - `LogoLoader({ full?: boolean, label?: string = 'Cargando…' })`: `role="status"`, the label visible under the mark.
  - `Skeleton({ rows?: number = 5 })`: `role="status"` with a visually hidden «Cargando…».
  - `Button({ busy })`: sets `aria-busy`, disables, and prepends a breathing «S» monogram (`aria-hidden`).

- [ ] **Step 1: Tests:**
  - `LogoLoader` is found by `getByRole('status')` with text «Cargando…».
  - `Skeleton rows={3}` renders 3 rows and `getByText('Cargando…')`.
  - `Button busy` is disabled with `aria-busy="true"`.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement. The SVG text uses classes `logo-draw` (stroke-dasharray draw) and `logo-breathe`.
- [ ] **Step 4:** Run the whole web suite. Expected: PASS, with existing tests that query «Cargando…» still green.
- [ ] **Step 5:** Commit `feat(web): brand loaders and skeletons`.

### Task 4: Top progress bar

**Files:**
- Modify: `web/src/api.ts` (in-flight counter)
- Create: `web/src/components/TopProgress.tsx`
- Test: `web/src/components/TopProgress.test.tsx`

**Interfaces:**
- Produces:
  - `subscribeInflight(fn: (n: number) => void): () => void` in `api.ts`. It is called with the count after each change, and the count is incremented and decremented in `request` with `try/finally`.
  - `TopProgress()`: renders `<div role="progressbar" aria-label="Actualizando">` only when the count has stayed > 0 for 150 ms. When the count drops to 0, it hides after the 150 ms exit.

- [ ] **Step 1: Tests** (`vi.useFakeTimers`):
  - A request resolving at 100 ms never shows the bar.
  - One resolving at 400 ms shows it after 150 ms and removes it after it ends.
  - Two overlapping requests keep it until the second ends.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit `feat(web): top progress bar for API activity`.

### Task 5: Collapsible sidebar, drawer, glass header and account menu

**Files:**
- Modify: `web/src/layout/nav.ts`:
  - `icon: LucideIcon` on items;
  - groups Comercial, Operación, Finanzas, **Gestión TIC** (was Sistema), Configuración;
  - future disabled items for v0.4.0+: Mesa de ayuda, Inventario tecnológico, Cronograma TIC, Servidores TIC, Panel gerencial, Atención al cliente, Comunicaciones.
- Create: `web/src/layout/useSidebar.ts`
- Create: `web/src/layout/Sidebar.tsx`
- Create: `web/src/layout/AccountMenu.tsx`
- Modify: `web/src/layout/AppShell.tsx` (glass header, `TopProgress`, footer «Veta v0.3.0 · Supellex Home», `enter-page` keyed by pathname)
- Test: `web/src/layout/Sidebar.test.tsx`; update `nav.test.ts` for the rename

**Interfaces:**
- Consumes: `useTheme` (Task 2), `TopProgress` (Task 4), `LogoMark` (Task 3).
- Produces:
  - `useSidebar(): { mode: 'expanded' | 'rail'; toggle(): void; drawerOpen: boolean; openDrawer(): void; closeDrawer(): void }`, persisting `veta.nav`.
  - The menu button is a single `<button aria-controls="menu-lateral" aria-expanded>`:
    - on desktop (`matchMedia('(min-width: 1024px)')`) it toggles the mode;
    - otherwise it opens the drawer.

- [ ] **Step 1: Tests:**
  - On desktop the button toggles `rail` and the choice persists to `veta.nav`.
  - In rail mode, `getByRole('link', {name: 'Usuarios y roles'})` still resolves.
  - A stored `'x'` is treated as `expanded`.
  - On mobile, the button opens a dialog drawer; Escape closes it and focus returns to the button.
  - Navigating by a link closes the drawer.
  - The account menu opens, «Oscuro» sets `data-theme="dark"`, and «Cerrar sesión» calls `POST /auth/logout`.
  - `nav.test.ts` expects the group «Gestión TIC».
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement per spec §7. Rail tooltips are CSS (`group-hover`/`group-focus-visible`) showing the label. The active indicator is the active link's background with a `transform` transition.
- [ ] **Step 4:** Run the whole web suite. Expected: PASS.
- [ ] **Step 5:** Commit `feat(web): collapsible glass sidebar and account menu`.

### Task 6: Migrate pages and sign-in to tokens

**Files:**
- Modify:
  - every `web/src/**/*.tsx` using `bg-white` → `bg-surface` (inputs) or `glass-1` (containers);
  - `bg-soft` → `bg-surface-2`;
  - `text-dark` → `text-title`;
  - `border-brand-50` → `border-field`;
  - `text-brand-700` (on light) → `text-brand-ink`.
- Modify: `web/src/components/Brand.tsx` (`AuthLayout`: `glass-nav` brand panel with `LogoMark animate`, `glass-1` form card on `atmosphere`)
- Modify: `web/src/components/ui.tsx` (`PageHeader` gets an optional `text` prop and `stagger` on main content)

- [ ] **Step 1:** Run `grep -rn "bg-white\|text-dark\|bg-soft\|border-brand-50" web/src --include=*.tsx`. The list is the work.
- [ ] **Step 2:** Replace and run the whole web suite plus `npm run typecheck`. Expected: PASS.
- [ ] **Step 3:** Run the grep again. Expected: no matches (except `bg-dark` decisions documented in Brand).
- [ ] **Step 4:** Commit `refactor(web): pages on semantic tokens`.

### Task 7: Release v0.3.0 and visual check

**Files:**
- Modify: `web/package.json` (0.3.0), `deploy/.env.example` (`VETA_VERSION=v0.3.0`), `CHANGELOG.md`

- [ ] **Step 1:** Run `make lint test web-test` and `cd web && npm run build`. Expected: all exit 0.
- [ ] **Step 2:** Visual check. Run the API with the local DB, take Chromium screenshots at 390 and 1440 px, light and dark, of login, dashboard and catalog, and review them for overflow, contrast and glass levels.
- [ ] **Step 3:** Commit `chore: release v0.3.0`.
