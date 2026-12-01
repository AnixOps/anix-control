// How a node's Agent reaches Control and the state of its Agent certificate,
// read from the transport inventory (GET /api/v4/kernel/agents/transports,
// docs/architecture/node-ops-service.md). The node list asks for the nodes
// of one page, the node page for one node; both join the answer to the v2
// node by its inventory name, `proxy-<id>` (Node, not ForwardNode).

export const CONNECTION_TYPES = Object.freeze(['mtls_stream', 'offline'])
export const CERTIFICATE_STATES = Object.freeze(['valid', 'revoked', 'expired', 'none'])

// The inventory's name of a proxy node.
export function nodeRef(id) {
  return `proxy-${id}`
}

// The answer's nodes by their `node` name.
export function indexTransports(inventory) {
  const nodes = Array.isArray(inventory?.nodes) ? inventory.nodes : []
  return new Map(nodes.filter(node => node && node.node).map(node => [String(node.node), node]))
}

// The chip's tone. A mutual-TLS stream is the only Agent channel; offline is
// plain, because the node's status badge already says so.
export function connectionTone(type) {
  switch (type) {
    case 'mtls_stream': return 'success'
    default: return 'neutral'
  }
}

export function connectionTypeOf(entry) {
  const type = entry?.connection?.type
  return CONNECTION_TYPES.includes(type) ? type : 'offline'
}

function timeOf(value) {
  const time = value ? Date.parse(value) : NaN
  return Number.isFinite(time) ? time : null
}

// The node's certificate as the screens show it. `last_certificate` is the
// newest record in any state (so a revoked or expired one still shows when it
// ended and why); `certificate_state` says which state that is. A valid
// certificate past `renew_after` means the Agent did not renew in time.
export function certificateOf(entry, now = Date.now()) {
  const state = CERTIFICATE_STATES.includes(entry?.certificate_state) ? entry.certificate_state : 'none'
  const record = entry?.last_certificate || entry?.certificate || null
  const renewAfter = record?.renew_after || null
  const overdue = state === 'valid' && timeOf(renewAfter) !== null && timeOf(renewAfter) < now
  let tone = 'neutral'
  if (state === 'valid') tone = overdue ? 'warning' : 'success'
  else if (state === 'revoked' || state === 'expired') tone = 'danger'
  return {
    state,
    overdue,
    tone,
    serial: record?.serial || '',
    issuedAt: record?.issued_at || null,
    notAfter: record?.not_after || null,
    renewAfter,
    revokedAt: record?.revoked_at || null,
    revokeReason: record?.revoke_reason || ''
  }
}

// How long after its end an offline node's Agent may still renew its expired
// certificate (agentpki.ExpiredRenewalGrace), and how long before its end a
// valid one is called out.
const RENEWAL_GRACE_MS = 90 * 24 * 3600 * 1000
const EXPIRY_WARNING_MS = 2 * 24 * 3600 * 1000

// The notice an offline node's certificate calls for, or null: `expiring`
// (ends soon, renews once the node is back), `grace` (ended, the Agent still
// renews until `date`) or `reenroll` (past the grace, or gone after it: the
// node needs a new enrollment). An online Agent renews by itself.
export function certificateNoticeOf(entry, now = Date.now()) {
  if (!entry || connectionTypeOf(entry) !== 'offline') return null
  const { state, notAfter } = certificateOf(entry, now)
  const end = timeOf(notAfter)
  if (state === 'valid' && end !== null && end - now <= EXPIRY_WARNING_MS) return { kind: 'expiring', date: notAfter }
  if (state === 'expired' && end !== null) {
    const graceEnd = end + RENEWAL_GRACE_MS
    return graceEnd > now ? { kind: 'grace', date: new Date(graceEnd).toISOString() } : { kind: 'reenroll', date: notAfter }
  }
  // Records are pruned once the grace has passed: a node that was seen has had one.
  if (state === 'none' && entry.last_seen_at) return { kind: 'reenroll', date: null }
  return null
}
