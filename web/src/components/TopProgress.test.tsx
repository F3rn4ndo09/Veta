import { act, cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '../api'
import { TopProgress } from './TopProgress'

/** fetch stub whose responses resolve after the given delays (ms), in call order. */
function slowFetch(...delays: number[]) {
  let i = 0
  vi.stubGlobal('fetch', vi.fn(() => {
    const ms = delays[i++] ?? 0
    return new Promise<Response>((r) => setTimeout(() => r(new Response('{}', { status: 200 })), ms))
  }))
}

const bar = () => screen.queryByRole('progressbar', { name: 'Actualizando' })

async function advance(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
}

describe('TopProgress', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => {
    cleanup()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('never shows for a fast request', async () => {
    slowFetch(100)
    render(<TopProgress />)
    const p = api.get('/x')
    await advance(120)
    await p
    expect(bar()).toBeNull()
    await advance(400)
    expect(bar()).toBeNull()
  })

  it('shows after 150 ms for a slow request and leaves when it ends', async () => {
    slowFetch(400)
    render(<TopProgress />)
    const p = api.get('/x')
    await advance(100)
    expect(bar()).toBeNull()
    await advance(60)
    expect(bar()).not.toBeNull()
    await advance(300)
    await p
    await advance(200)
    expect(bar()).toBeNull()
  })

  it('stays while overlapping requests are in flight', async () => {
    slowFetch(300, 800)
    render(<TopProgress />)
    const a = api.get('/a')
    const b = api.get('/b')
    await advance(400)
    await a
    expect(bar()).not.toBeNull()
    await advance(500)
    await b
    await advance(200)
    expect(bar()).toBeNull()
  })
})
