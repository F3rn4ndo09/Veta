/// <reference types="vitest/config" />
import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { readFileSync, readdirSync, rmSync } from 'node:fs'
import { join, resolve } from 'node:path'

const outDir = resolve(import.meta.dirname, '../internal/web/dist')
const pkg = JSON.parse(readFileSync(resolve(import.meta.dirname, 'package.json'), 'utf8')) as { version: string }

// Vite's emptyOutDir would also delete dist/.gitkeep, which is committed so
// that `go build`/`go test` compile (//go:embed all:dist) without Node.
function cleanOutDir(): Plugin {
  return {
    name: 'veta-clean-outdir',
    apply: 'build',
    buildStart() {
      for (const name of readdirSync(outDir)) {
        if (name !== '.gitkeep') rmSync(join(outDir, name), { recursive: true, force: true })
      }
    },
  }
}

// The build lands in internal/web/dist, which the Go binary embeds.
export default defineConfig({
  plugins: [react(), tailwindcss(), cleanOutDir()],
  // Shown in the footer ("Veta v0.3.0").
  define: { __APP_VERSION__: JSON.stringify(pkg.version) },
  build: {
    outDir,
    emptyOutDir: false,
    // CSP forbids inline scripts and data: fonts; keep every asset a file.
    assetsInlineLimit: 0,
    modulePreload: { polyfill: false },
  },
  server: {
    proxy: { '/api': 'http://localhost:8080' },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test-setup.ts'],
    css: false,
  },
})
