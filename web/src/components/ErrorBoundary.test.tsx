import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { calls, mockFetch } from '../testing'
import { ErrorBoundary } from './ErrorBoundary'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function Boom(): never {
  throw new Error('render exploded')
}

describe('ErrorBoundary', () => {
  it('shows a fallback and reports the error', async () => {
    const fetch = mockFetch({ 'POST /api/v1/telemetry/client-errors': new Response(null, { status: 202 }) })
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {})
    render(<ErrorBoundary><Boom /></ErrorBoundary>)
    expect(screen.getByRole('alert').textContent).toContain('Algo salió mal')
    await vi.waitFor(() => expect(calls(fetch, 'POST', '/api/v1/telemetry/client-errors')).toHaveLength(1))
    expect(calls(fetch, 'POST', '/api/v1/telemetry/client-errors')[0].body).toMatchObject({ message: 'render exploded' })
    spy.mockRestore()
  })
})
