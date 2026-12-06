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
      const entry = byNode.get(member.node_ref) || { others: [], keyWarnings: [], unmanagedPeerAddresses: new Set() }
      if (member.home) Object.assign(entry, member, { region, others: entry.others, keyWarnings: entry.keyWarnings })
      else entry.others.push({ region, address: member.address })
      for (const code of Array.isArray(member.warnings) ? member.warnings : []) {
        if (!entry.keyWarnings.includes(code)) entry.keyWarnings.push(code)
      }
      for (const address of member.unmanaged_peer_addresses || []) {
        entry.unmanagedPeerAddresses.add(address)
      }
      byNode.set(member.node_ref, entry)
    }
  }
  return [...byNode.values()].filter(row => row.region)
}

// isLegacyLocalId tells whether a reported network id has the form of the
// ids the Agent gives the local legacy networks it keeps.
const LEGACY_LOCAL_ID = /^legacy-local(-[0-9]+)?$/
export function isLegacyLocalId(id) {
  return typeof id === 'string' && LEGACY_LOCAL_ID.test(id)
}

// isKeptLocalNetwork follows the panel's decision (internal/meshregion
// legacylocal.go): a reported network is a kept local one only when its id
// is NOT among the ids the panel delivers to the node (delivered_ids) and
// has the form legacy-local[-N]. Without delivered_ids the form decides.
export function isKeptLocalNetwork(member, id) {
  const delivered = Array.isArray(member?.delivered_ids) ? member.delivered_ids : []
  return isLegacyLocalId(id) && !delivered.includes(id)
}

// panelNetworks are the networks of a member's last status that the panel
// delivered: the kept local legacy networks are shown on their own
// (localLegacy) and take no part in the member's state or alerts.
function panelNetworks(member) {
  const networks = Array.isArray(member?.status?.networks) ? member.status.networks : []
  return networks.filter(network => !isKeptLocalNetwork(member, network?.id))
}

// unmanagedDetail answers the Agent's detail text of legacy_network_unmanaged
// on a network the panel delivered (shown as a hint), '' for none.
export function unmanagedDetail(member) {
  for (const network of panelNetworks(member)) {
    const alert = (Array.isArray(network?.alerts) ? network.alerts : []).find(entry => entry?.code === 'legacy_network_unmanaged' && entry?.detail)
    if (alert) return String(alert.detail)
  }
  return ''
}

// portConflictDetail answers the detail (the port number) of the alert with
// the reason port_conflict on a network the panel delivered, '' for none. The
// warning itself comes from the reason, never from the detail.
export function portConflictDetail(member) {
  for (const network of panelNetworks(member)) {
    const alert = (Array.isArray(network?.alerts) ? network.alerts : []).find(entry => entry?.code === 'legacy_network_unmanaged' && entry?.reason === 'port_conflict' && entry?.detail)
    if (alert) return String(alert.detail)
  }
  return ''
}

// localLegacy answers the local legacy networks the panel reports for a
// member: [{ id, name, running, address, alerts, refused }].
export function localLegacy(member) {
  return Array.isArray(member?.local_legacy) ? member.local_legacy : []
}

// heldForLocalLegacy lists the names of the local legacy networks registered
// for a node that are not yet entered under "Legacy networks" while its Agent
// does not report mesh_legacy_keep: the panel sends such a node no mesh
// configuration (internal/meshregion localhold.go).
export function heldForLocalLegacy(member) {
  return Array.isArray(member?.held_for_local_legacy) ? member.held_for_local_legacy : []
}

// lacksRegionProbe tells whether a node that reported its features does not
// list mesh_region_probe, so its kernel needs an upgrade.
export function lacksRegionProbe(member) {
  const features = member?.status?.features
  return Array.isArray(features) && !features.includes('mesh_region_probe')
}

// Codes whose label names the peer (detail is its underlay address).
const PEER_ALERTS = new Set(['unencrypted_refused', 'handshake_refused', 'secret_mismatch', 'security_mismatch'])

// statusSummary answers { state, alerts } of a member: state is none,
// lost, running, pending (a network the kernel holds until the admission
// list names its key, failure native_keys_pending) or stopped; alerts the
// { code, detail } pairs of every network's alerts and of its failure (such
// as peer_not_native). Codes whose label names the peer (PEER_ALERTS) keep
// the kernel's detail, the peer's underlay address, and are deduplicated by
// code and detail; an entry of such a code without detail is dropped when the
// same code also has one. Every other code is shown once, with detail ''.
export function statusSummary(member, now = Date.now()) {
  if (!member?.status) return { state: 'none', alerts: [] }
  const networks = panelNetworks(member)
  const entries = network => [...(Array.isArray(network?.alerts) ? network.alerts : []), network?.failure]
    .map(entry => ({ code: entry?.code, detail: PEER_ALERTS.has(entry?.code) && typeof entry?.detail === 'string' ? entry.detail : '' }))
  // legacy_network_unmanaged on a delivered network is the member warning
  // local_legacy_config_unreadable, shown by the page.
  const seen = new Map()
  for (const entry of networks.flatMap(entries)) {
    if (typeof entry.code !== 'string' || !entry.code || entry.code === 'legacy_network_unmanaged') continue
    seen.set(`${entry.code}\u0000${entry.detail}`, entry)
  }
  const alerts = [...seen.values()].filter(entry => entry.detail || ![...seen.values()].some(other => other.code === entry.code && other.detail))
  const received = Date.parse(member.status_received_at || '')
  if (Number.isFinite(received) && now - received > STATUS_STALE_MS) return { state: 'lost', alerts }
  const running = networks.length > 0 && networks.every(network => network?.running)
  if (running) return { state: 'running', alerts }
  const held = network => network?.failure?.code === 'native_keys_pending' ||
    (Array.isArray(network?.alerts) && network.alerts.some(alert => alert?.code === 'native_keys_pending'))
  const pending = networks.length > 0 && networks.every(network => network?.running || held(network))
  return { state: pending ? 'pending' : 'stopped', alerts }
}


// alertLabel answers the label of a statusSummary alert: the key
// mesh.page.alerts.<code>_peer with {peer} when the alert has a detail and
// the code names a peer, else mesh.page.alerts.<code>, else the raw code.
export function alertLabel(t, te, alert) {
  const code = alert?.code || ''
  if (alert?.detail && PEER_ALERTS.has(code) && te(`mesh.page.alerts.${code}_peer`)) return t(`mesh.page.alerts.${code}_peer`, { peer: alert.detail })
  return te(`mesh.page.alerts.${code}`) ? t(`mesh.page.alerts.${code}`) : code
}

// securityBadges answers the codes that mark the networks of a member's last
// status, from the Agent-reported field networks[].forward_secrecy:
// no_forward_secrecy when a running network reports forward_secrecy false
// (it is not in secure mode). A stopped network always reports false, so it
// is ignored; a missing or non-boolean field means unknown and gives no code.
export function securityBadges(member) {
  return panelNetworks(member).some(network => network?.running === true && network?.forward_secrecy === false)
    ? ['no_forward_secrecy']
    : []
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

// parseLegacyMemberLines reads the batch of a legacy network's delivery set:
// one node per line, "<node ref> <address>" with spaces, a comma or a tab
// between. Empty lines are skipped. It answers [{ node_ref, address }], or
// null when a line does not have exactly the two parts.
export function parseLegacyMemberLines(text) {
  const entries = []
  for (const line of String(text ?? '').split('\n')) {
    if (!line.trim()) continue
    const parts = line.trim().split(/[\s,]+/).filter(Boolean)
    if (parts.length !== 2) return null
    entries.push({ node_ref: parts[0], address: parts[1] })
  }
  return entries
}

export function meshErrorMessage(error) {
  const answer = error?.response?.data
  return answer?.error?.message || answer?.message || error?.message || String(error)
}

// The text of a refusal: the copy of meshAddr.errors.<code> when the panel has
// one for the answer's error code, else the answer's own message.
export function meshErrorText(error, t, te) {
  const code = error?.response?.data?.error?.code
  const key = `meshAddr.errors.${code}`
  return code && te(key) ? t(key) : meshErrorMessage(error)
}

export function isFeatureDisabled(error) {
  return error?.response?.status === 404 && error?.response?.data?.error?.code === 'feature_disabled'
}

// enrollmentState is used, expired or valid.
export function enrollmentState(enrollment, now = Date.now()) {
  if (enrollment.used_at) return 'used'
  return Date.parse(enrollment.expires_at) <= now ? 'expired' : 'valid'
}

// isWindowsMember tells whether the node's last status reports Windows: a
// Windows node cannot be a host group gateway or backup gateway. A node with
// no report is not claimed to be Windows; the panel refuses by what it records.
export function isWindowsMember(member) {
  return String(member?.status?.platform || '').trim().toLowerCase() === 'windows'
}

// hostGroupAdvertiser answers what the last statuses say about a host group
// (cidr is its segment): null when no fresh status lists the group (an older
// kernel does not report hostGroups, so nothing is claimed); otherwise
// { advertiser, role, withheld }. advertiser is the node_ref of the node
// advertising the range now (role gateway or backup) or '' for none;
// withheld is true when the gateway yields the range because its host
// cannot carry it.
export function hostGroupAdvertiser(members, cidr, now = Date.now()) {
  let reported = false
  let advertiser = ''
  let role = ''
  let withheld = false
  for (const member of members || []) {
    const received = Date.parse(member?.status_received_at || '')
    if (Number.isFinite(received) && now - received > STATUS_STALE_MS) continue
    for (const network of panelNetworks(member)) {
      for (const group of Array.isArray(network?.hostGroups) ? network.hostGroups : []) {
        if (group?.cidr !== cidr) continue
        reported = true
        if (group.role === 'gateway' && group.withheld === true) withheld = true
        if (group.advertising === true && !advertiser) {
          advertiser = member.node_ref
          role = group.role === 'backup' ? 'backup' : 'gateway'
        }
      }
    }
  }
  return reported ? { advertiser, role, withheld } : null
}
