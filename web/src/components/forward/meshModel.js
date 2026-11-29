// Helpers of the 组网 page (internal/meshregion): the members table rows
// and the summary of a node's last mesh status
// (docs/design/mesh-regions/agent-contract.md).

// A status older than this means the node's control link is lost: the
// Agent reports every minute.
export const STATUS_STALE_MS = 3 * 60 * 1000

// memberRows answers one row per node (its home membership) with its home
// region and, for a boundary node, its addresses in the other regions;
// keyWarnings are the warnings of all its memberships, once each.
export function memberRows(regions) {
  const byNode = new Map()
  for (const region of regions) {
    for (const member of region.members || []) {
      const entry = byNode.get(member.node_ref) || { others: [], keyWarnings: [] }
      if (member.home) Object.assign(entry, member, { region, others: entry.others, keyWarnings: entry.keyWarnings })
      else entry.others.push({ region, address: member.address })
      for (const code of Array.isArray(member.warnings) ? member.warnings : []) {
        if (!entry.keyWarnings.includes(code)) entry.keyWarnings.push(code)
      }
      byNode.set(member.node_ref, entry)
    }
  }
  return [...byNode.values()].filter(row => row.region)
}

// statusSummary answers { state, alerts } of a member: state is none,
// lost, running, pending (a network the kernel holds until the admission
// list names its key, failure native_keys_pending) or stopped; alerts the
// codes of every network's alerts and of its failure (such as
// peer_not_native).
export function statusSummary(member, now = Date.now()) {
  if (!member?.status) return { state: 'none', alerts: [] }
  const networks = Array.isArray(member.status.networks) ? member.status.networks : []
  const codes = network => [...(Array.isArray(network?.alerts) ? network.alerts : []).map(alert => alert?.code), network?.failure?.code]
  const alerts = [...new Set(networks.flatMap(codes).filter(code => typeof code === 'string' && code))]
  const received = Date.parse(member.status_received_at || '')
  if (Number.isFinite(received) && now - received > STATUS_STALE_MS) return { state: 'lost', alerts }
  const running = networks.length > 0 && networks.every(network => network?.running)
  if (running) return { state: 'running', alerts }
  const held = network => network?.failure?.code === 'native_keys_pending' ||
    (Array.isArray(network?.alerts) && network.alerts.some(alert => alert?.code === 'native_keys_pending'))
  const pending = networks.length > 0 && networks.every(network => network?.running || held(network))
  return { state: pending ? 'pending' : 'stopped', alerts }
}

// securityBadges answers the codes, in this order and once each, that mark
// the networks of a member's last status: no_forward_secrecy (a network with
// security standard), no_encryption (security none) and reference_peers (a
// network whose limitations include reference_peers). The fields come with
// kernel 0.3; a status without them gives no code.
export function securityBadges(member) {
  const networks = Array.isArray(member?.status?.networks) ? member.status.networks : []
  const limits = network => (Array.isArray(network?.limitations) ? network.limitations : [])
  const codes = []
  if (networks.some(network => network?.security === 'standard')) codes.push('no_forward_secrecy')
  if (networks.some(network => network?.security === 'none')) codes.push('no_encryption')
  if (networks.some(network => limits(network).includes('reference_peers'))) codes.push('reference_peers')
  return codes
}

// migrationProgress answers the progress of the move from the old network
// to the region networks over members, the rows of memberRows (one per node
// with an Agent), following core spec section 15.11.3:
// { migrated, inOld, total, bridges }, or null when no row reports a legacy
// network. A node that reports both a legacy and a managed network is a
// bridge (the panel cannot designate bridges yet) and is counted on neither
// side; bridges is their number. migrated are the non-bridge nodes that
// report a managed network and no legacy network, whether or not it runs.
// inOld is the union of (a) the non-bridge nodes that report a legacy
// network and (b) the members, listed in members[] of a bridge's legacy
// network (mesh-status.md: networks[].members[].address), that are not ours:
// whose address is not the own address (networks[].self.address) of the
// legacy network of any of our nodes, bridge or not, nor the reporting
// bridge's own; (b) is deduplicated by address across all bridges.
// total is migrated + inOld.
export function migrationProgress(members) {
  const networksOf = member => (Array.isArray(member?.status?.networks) ? member.status.networks : [])
  const address = value => (typeof value === 'string' ? value.trim().replace(/\/\d+$/, '') : '')
  const rows = (members || []).map(member => {
    const networks = networksOf(member)
    const legacy = networks.filter(network => network?.kind === 'legacy')
    const managed = networks.some(network => network?.kind === 'managed')
    return { legacy, managed, bridge: legacy.length > 0 && managed }
  })
  if (!rows.some(row => row.legacy.length > 0)) return null
  const ours = new Set()
  for (const row of rows) {
    for (const network of row.legacy) {
      const own = address(network.self?.address)
      if (own) ours.add(own)
    }
  }
  const foreign = new Set()
  for (const row of rows) {
    if (!row.bridge) continue
    for (const network of row.legacy) {
      const own = address(network.self?.address)
      for (const member of Array.isArray(network.members) ? network.members : []) {
        const found = address(member?.address)
        if (found && found !== own && !ours.has(found)) foreign.add(found)
      }
    }
  }
  const bridges = rows.filter(row => row.bridge).length
  const migrated = rows.filter(row => !row.bridge && row.managed).length
  const inOld = rows.filter(row => !row.bridge && row.legacy.length > 0).length + foreign.size
  return { migrated, inOld, total: migrated + inOld, bridges }
}

// deviceStatus answers { state, alerts } of an enrolled device without an
// Agent: its last report's summary, or lost when it has not reported and
// has not been seen for longer than STATUS_STALE_MS.
export function deviceStatus(device, now = Date.now()) {
  if (device?.status) return statusSummary(device, now)
  const seen = Date.parse(device?.last_seen_at || '')
  if (!Number.isFinite(seen) || now - seen > STATUS_STALE_MS) return { state: 'lost', alerts: [] }
  return { state: 'none', alerts: [] }
}

// inSharedAddressSpace tells whether cidr, an IPv4 range, overlaps
// 100.64.0.0/10, which other overlay software on the same machine often
// takes over whole (spec section 15.4).
export function inSharedAddressSpace(cidr) {
  const match = /^\s*(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/(\d{1,2})\s*$/.exec(String(cidr || ''))
  if (!match) return false
  const octets = match.slice(1, 5).map(Number)
  const bits = Number(match[5])
  if (octets.some(octet => octet > 255) || bits > 32) return false
  const address = octets.reduce((value, octet) => value * 256 + octet, 0)
  const size = 2 ** (32 - bits)
  const start = address - (address % size)
  const sharedStart = 100 * 2 ** 24 + 64 * 2 ** 16
  const sharedEnd = sharedStart + 2 ** 22
  return start < sharedEnd && sharedStart < start + size
}

// boundaryCount is the number of boundary nodes in a region.
export function boundaryCount(region) {
  return (region.members || []).filter(member => !member.home || member.boundary).length
}

// nameSuffixProblem applies the rule the panel and the kernel enforce on
// the intranet domain suffix (spec section 15.9.2, item 1), compared
// without surrounding spaces and one final dot, with ASCII letters in
// lowercase (no Unicode case mapping, as on the server): DNS labels
// of 1 to 63 lowercase letters, digits and inner hyphens, at most 172
// characters, under internal with at least two labels. It answers
// 'labels', 'length' or 'internal', or '' when the suffix is valid.
export function nameSuffixProblem(raw) {
  const suffix = String(raw ?? '').trim().replace(/\.$/, '').replace(/[A-Z]/g, letter => letter.toLowerCase())
  if (suffix.length > 172) return 'length'
  const labels = suffix.split('.')
  if (!labels.every(label => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(label))) return 'labels'
  if (labels.length < 2 || labels[labels.length - 1] !== 'internal') return 'internal'
  return ''
}

export function meshErrorMessage(error) {
  const answer = error?.response?.data
  return answer?.error?.message || answer?.message || error?.message || String(error)
}

export function isFeatureDisabled(error) {
  return error?.response?.status === 404 && error?.response?.data?.error?.code === 'feature_disabled'
}

// enrollmentState is used, expired or valid.
export function enrollmentState(enrollment, now = Date.now()) {
  if (enrollment.used_at) return 'used'
  return Date.parse(enrollment.expires_at) <= now ? 'expired' : 'valid'
}
