import { afterEach, describe, expect, it, vi } from 'vitest'
import { calls, mockFetch } from './testing'
import { report } from './telemetry'

afterEach(() => vi.unstubAllGlobals())

describe('report', () => {
  it('sends at most five reports a minute', async () => {
    const fetch = mockFetch({ 'POST /api/v1/telemetry/client-errors': new Response(null, { status: 202 }) })
    const t0 = 1_000_000
    const sent = Array.from({ length: 8 }, (_, i) => report('boom ' + i, '', t0 + i))
    expect(sent.filter(Boolean)).toHaveLength(5)
    expect(report('later', '', t0 + 61_000)).toBe(true)
    await vi.waitFor(() => expect(calls(fetch, 'POST', '/api/v1/telemetry/client-errors')).toHaveLength(6))
    expect(calls(fetch, 'POST', '/api/v1/telemetry/client-errors')[0].body).toMatchObject({ message: 'boom 0', path: '/' })
  })
})
