// Guards the motion and glass rules of the design (spec v0.3.0 §5).
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const css = readFileSync(resolve(__dirname, 'styles.css'), 'utf8')

describe('styles.css', () => {
  it('never transitions everything', () => {
    expect(css).not.toMatch(/transition:\s*all/)
    expect(css).not.toMatch(/transition-property:\s*all/)
  })

  it('never uses an ease-in curve', () => {
    expect(css).not.toMatch(/\bease-in\b(?!-out)/)
  })

  it('keeps every blur between 12 and 24 px', () => {
    const blurs = [...css.matchAll(/blur\((\d+)px\)/g)].map((m) => Number(m[1]))
    expect(blurs.length).toBeGreaterThan(0)
    for (const b of blurs) {
      expect(b).toBeGreaterThanOrEqual(12)
      expect(b).toBeLessThanOrEqual(24)
    }
  })

  it('never animates the backdrop filter', () => {
    const transitions = css.split('\n').filter((l) => /transition/.test(l))
    for (const l of transitions) expect(l).not.toMatch(/backdrop-filter|filter/)
  })

  it('defines the glass levels and their fallbacks', () => {
    for (const cls of ['.glass-1', '.glass-2', '.glass-3', '.glass-nav']) expect(css).toContain(cls)
    expect(css).toContain('prefers-reduced-motion')
    expect(css).toContain('prefers-reduced-transparency')
    expect(css).toContain('prefers-contrast: more')
    expect(css).toMatch(/@supports not \(+backdrop-filter/)
  })
})
