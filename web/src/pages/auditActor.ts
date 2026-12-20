// Who an audit row is attributed to. Rows without a user are anonymous
// (e.g. a login with an unknown email) or the server's own. Only the
// server-side CLI writes both user_agent and request_id "cli": the HTTP layer
// refuses "cli" as a client request ID, so a request cannot pose as the CLI.

export interface ActorFields {
  user_id: string | null
  user_agent: string
  request_id: string
}

export function actorLabel(ev: ActorFields, names: Record<string, string>): string {
  if (ev.user_id) return names[ev.user_id] ?? ev.user_id.slice(0, 8)
  if (ev.user_agent === 'cli' && ev.request_id === 'cli') return 'CLI'
  return 'Anónimo / sistema'
}
