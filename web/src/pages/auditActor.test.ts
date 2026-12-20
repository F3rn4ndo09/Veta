import { describe, expect, it } from 'vitest'
import { actorLabel } from './auditActor'

describe('actorLabel', () => {
  it('names users, then falls back to a short id', () => {
    expect(actorLabel({ user_id: 'abcdef12-0000', user_agent: 'x', request_id: 'r' }, { 'abcdef12-0000': 'Ana' })).toBe('Ana')
    expect(actorLabel({ user_id: 'abcdef12-0000', user_agent: 'cli', request_id: 'cli' }, {})).toBe('abcdef12')
  })
  it('labels CLI rows only when both markers are present', () => {
    expect(actorLabel({ user_id: null, user_agent: 'cli', request_id: 'cli' }, {})).toBe('CLI')
    expect(actorLabel({ user_id: null, user_agent: 'cli', request_id: '3f2a' }, {})).toBe('Anónimo / sistema')
    expect(actorLabel({ user_id: null, user_agent: 'Mozilla/5.0', request_id: 'cli' }, {})).toBe('Anónimo / sistema')
  })
})
