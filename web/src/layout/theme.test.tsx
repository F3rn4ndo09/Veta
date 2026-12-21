import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { applyStoredTheme, useTheme } from './theme'

type Listener = (e: { matches: boolean }) => void

function stubDarkQuery(initial: boolean) {
  const listeners: Listener[] = []
  const mql = {
    matches: initial,
    media: '(prefers-color-scheme: dark)',
    addEventListener: (_: string, l: Listener) => listeners.push(l),
    removeEventListener: (_: string, l: Listener) => listeners.splice(listeners.indexOf(l), 1),
  }
  vi.stubGlobal('matchMedia', vi.fn(() => mql))
  return (matches: boolean) => {
    mql.matches = matches
    listeners.forEach((l) => l({ matches }))
  }
}

describe('theme', () => {
  beforeEach(() => {
    localStorage.clear()
    delete document.documentElement.dataset.theme
  })
  afterEach(() => vi.unstubAllGlobals())

  it('stores a chosen theme and applies it to the document', () => {
    stubDarkQuery(false)
    const { result } = renderHook(() => useTheme())
    act(() => result.current.setChoice('dark'))
    expect(result.current.resolved).toBe('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(localStorage.getItem('veta.theme')).toBe('dark')
  })

  it('treats an unknown stored value as the system theme', () => {
    stubDarkQuery(false)
    localStorage.setItem('veta.theme', 'bogus')
    const { result } = renderHook(() => useTheme())
    expect(result.current.choice).toBe('system')
    expect(result.current.resolved).toBe('light')
  })

  it('follows the operating system while on system', () => {
    const setDark = stubDarkQuery(false)
    const { result } = renderHook(() => useTheme())
    expect(document.documentElement.dataset.theme).toBe('light')
    act(() => setDark(true))
    expect(result.current.resolved).toBe('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
  })

  it('applies the stored theme before the first render', () => {
    stubDarkQuery(false)
    localStorage.setItem('veta.theme', 'dark')
    applyStoredTheme()
    expect(document.documentElement.dataset.theme).toBe('dark')
  })
})
