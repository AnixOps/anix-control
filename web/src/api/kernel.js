import request from '@/utils/request'

const KERNEL_API_BASE_URL = '/api/v3'
const KERNEL_V4_API_BASE_URL = '/api/v4'
const PANEL_API_BASE_URL = '/api/v5'

function v3(config) {
  return request({ ...config, baseURL: KERNEL_API_BASE_URL })
}

function v4(config) {
  return request({ ...config, baseURL: KERNEL_V4_API_BASE_URL })
}

function v5(config) {
  return request({ ...config, baseURL: PANEL_API_BASE_URL })
}

function unwrap(response) {
  return response?.data ?? response
}

function operationResult(response) {
  const result = response?.data?.data ?? response?.data ?? response
  if (!result || typeof result !== 'object' || Array.isArray(result)) return result
  return {
    ...result,
    operation_id: response?.headers?.['x-anixops-operation-id'] || '',
    operation_chain: response?.headers?.['x-anixops-operation-chain'] || '',
  }
}

export async function getKernelPlugins() {
  return unwrap(await v3({ url: '/plugins', method: 'get' }))
}

export async function getKernelPluginReleases(pluginID) {
  if (pluginID) {
    return unwrap(await v3({ url: '/plugin-releases', method: 'get', params: { plugin_id: pluginID } }))
  }
  return unwrap(await v3({ url: '/plugin-releases', method: 'get' }))
}

export async function getKernelInstallations() {
  return unwrap(await v3({ url: '/plugin-installations', method: 'get' }))
}

export async function getKernelNodeAssignments(nodeID) {
  return unwrap(await v3({ url: `/nodes/${nodeID}/assignments`, method: 'get' }))
}

// Restarts a built-in package's host: the only installation action (the
// built-in packages are installed, upgraded and enabled at every start).
export async function restartKernelInstallation(installationID, idempotencyKey) {
  return operationResult(await v3({
    url: `/plugin-installations/${installationID}/actions`,
    method: 'post',
    data: { action: 'restart', idempotency_key: idempotencyKey },
    rawResponse: true,
  }))
}

export async function getKernelInstallationConfig(installationID) {
  return unwrap(await v3({ url: `/plugin-installations/${installationID}/config`, method: 'get' }))
}

export async function updateKernelInstallationConfig(installationID, config, expectedRevision) {
  const data = { config }
  if (expectedRevision !== undefined && expectedRevision !== null) {
    data.expected_revision = expectedRevision
  }
  return operationResult(await v3({
    url: `/plugin-installations/${installationID}/config`,
    method: 'put',
    data,
    rawResponse: true,
  }))
}

export async function getKernelScopes() {
  return unwrap(await v3({ url: '/service-scopes', method: 'get' }))
}

export async function getKernelAccessGroups(scopeID) {
  const config = { url: '/access-groups', method: 'get' }
  if (scopeID) {
    config.params = { scope_id: scopeID }
  }
  return unwrap(await v3(config))
}

export async function getKernelAccessGroupDetail(groupID) {
  return unwrap(await v3({ url: `/access-groups/${groupID}`, method: 'get' }))
}

export async function createKernelAccessGroup(group) {
  return unwrap(await v3({ url: '/access-groups', method: 'post', data: group }))
}

export async function updateKernelAccessGroup(groupID, group) {
  return unwrap(await v3({ url: `/access-groups/${groupID}`, method: 'put', data: group }))
}

export async function deleteKernelAccessGroup(groupID) {
  return unwrap(await v3({ url: `/access-groups/${groupID}`, method: 'delete' }))
}

export async function addKernelAccessGroupUser(groupID, userID) {
  return unwrap(await v3({ url: `/access-groups/${groupID}/users`, method: 'post', data: { user_id: userID } }))
}

export async function removeKernelAccessGroupUser(groupID, userID) {
  return unwrap(await v3({ url: `/access-groups/${groupID}/users/${userID}`, method: 'delete' }))
}

export async function addKernelAccessGroupPlan(groupID, planID) {
  return unwrap(await v3({ url: `/access-groups/${groupID}/plans`, method: 'post', data: { plan_id: planID } }))
}

export async function removeKernelAccessGroupPlan(groupID, planID) {
  return unwrap(await v3({ url: `/access-groups/${groupID}/plans/${planID}`, method: 'delete' }))
}

export async function createKernelResourceGrant(grant) {
  return unwrap(await v3({ url: '/resource-grants', method: 'post', data: grant }))
}

export async function deleteKernelResourceGrant(grantID) {
  return unwrap(await v3({ url: `/resource-grants/${grantID}`, method: 'delete' }))
}

export async function upsertKernelQuotaPolicy(policy) {
  return unwrap(await v3({ url: '/quota-policies', method: 'put', data: policy }))
}

export async function deleteKernelQuotaPolicy(policyID) {
  return unwrap(await v3({ url: `/quota-policies/${policyID}`, method: 'delete' }))
}

export async function resolveKernelAccess({ userID, scopeID, planID }) {
  const params = { user_id: userID, scope_id: scopeID }
  if (planID) {
    params.plan_id = planID
  }
  return unwrap(await v3({ url: '/access-groups/resolve', method: 'get', params }))
}

export async function getAdminCapabilities() {
  return unwrap(await v3({ url: '/capabilities', method: 'get' }))
}

// The agent transport inventory (A2-6), /api/v4: each node's last agent
// transport, agent version, certificate (state, last_certificate with
// not_after / renew_after / revoked_at / revoke_reason) and connection type.
// The argument is { nodes }, where nodes are "proxy-<id>" / "forward-<id>"
// names (at most 200, one comma separated `node` value) and the answer keeps
// those nodes only.
export async function getKernelAgentTransports({ nodes = [] } = {}) {
  const config = { url: '/kernel/agents/transports', method: 'get' }
  const params = {}
  const names = [...new Set((Array.isArray(nodes) ? nodes : []).map(String).filter(Boolean))]
  if (names.length) params.node = names.join(',')
  if (Object.keys(params).length) config.params = params
  return unwrap(await v4(config))
}

// Staged Agent upgrades (O4, H19): campaigns push an Agent release in canary
// batches and roll a batch back when more than 5% of it fails. Reads are for
// administrators; start, pause, resume and abort for super administrators.
export async function listKernelAgentUpgrades(limit) {
  const config = { url: '/kernel/agents/upgrades', method: 'get' }
  if (limit) config.params = { limit }
  return unwrap(await v4(config))
}

// What an upgrade would do now: the Agent release a campaign pushes by
// default (target_version, "" when Control's https address is not set),
// this Control's release, the nodes it would include (eligible_nodes), the
// default batches with the H19 minimums, the active campaign's id, and
// can_start (super administrators).
export async function getKernelAgentUpgradePlan() {
  return unwrap(await v4({ url: '/kernel/agents/upgrade-plan', method: 'get' }))
}

// Uploads anx-node release files (field files: SHA256SUMS, SHA256SUMS.sig
// and packages of one version) into agent_install.artifact_dir. Control
// checks the signature against its built-in kernel release key only.
// Super administrators. A package is tens of MB, so the client's 5 s
// timeout does not apply.
export async function uploadKernelRelease(formData) {
  return unwrap(await v4({ url: '/kernel/agents/kernel-releases', method: 'post', data: formData, timeout: 0 }))
}

export async function startKernelAgentUpgrade(input = {}) {
  return unwrap(await v4({ url: '/kernel/agents/upgrades', method: 'post', data: input }))
}

export async function pauseKernelAgentUpgrade(id) {
  return unwrap(await v4({ url: `/kernel/agents/upgrades/${encodeURIComponent(id)}/pause`, method: 'post' }))
}

export async function resumeKernelAgentUpgrade(id) {
  return unwrap(await v4({ url: `/kernel/agents/upgrades/${encodeURIComponent(id)}/resume`, method: 'post' }))
}

export async function abortKernelAgentUpgrade(id, rollback = false) {
  return unwrap(await v4({ url: `/kernel/agents/upgrades/${encodeURIComponent(id)}/abort`, method: 'post', data: { rollback } }))
}

// Node diagnostics (5.0 node page, 诊断), `node` is "proxy-<id>" or
// "forward-<id>". The listing says what the node's Agent session runs
// (connected, diagnostics, forward_checks, actions, services, can_restart)
// and, for a proxy node, its newest recorded tasks.
export async function getKernelNodeDiagnostics(node, limit) {
  const config = { url: `/kernel/nodes/${encodeURIComponent(node)}/diagnostics`, method: 'get' }
  if (limit) config.params = { limit }
  return unwrap(await v4(config))
}

// Runs one whitelisted action on the node's Agent and waits for its result
// (the request lasts up to timeoutSeconds, 1 to 120, default 30):
// service_status, service_restart (super administrators), log_tail
// ({ service, lines }) and the forward checks forward.listen,
// forward.port_conflict, forward.connect, forward.udp_probe ({ route_id,
// hop_index }). The answer is { task_id, node, action, params, success,
// output, error, duration_ms, result? }; success false is an answer too.
// Refusals carry error.code: node_offline, diagnostics_unsupported,
// node_pending_approval, diagnostic_busy (409), super_admin_required (403),
// action_not_allowed, invalid_params (400), diagnostic_timeout (504),
// agent_error (502).
export async function runKernelNodeDiagnostic(node, { action, params = {}, timeoutSeconds } = {}) {
  const data = { action, params }
  const seconds = Number(timeoutSeconds) > 0 ? Number(timeoutSeconds) : 30
  if (timeoutSeconds) data.timeout_seconds = seconds
  return unwrap(await v4({
    url: `/kernel/nodes/${encodeURIComponent(node)}/diagnostics`,
    method: 'post',
    data,
    timeout: (seconds + 10) * 1000
  }))
}

// Reality target probing (目标站探测), `node` is "proxy-<id>". The report
// is { report: { node_id, node_address, current: [{ protocol_id, name,
// server_name, dest }], recommended, targets: [{ server_name, port, verdict
// (ok | failed | error), score, used_by, probed_at, error, result }] },
// support: { connected, capable, agent_version }, auto: { enabled,
// next_run_at, last_run_at, last_switch_at, fail_streak, last_outcome },
// default_candidates }.
export async function getKernelRealityTargets(node) {
  return unwrap(await v4({ url: `/kernel/nodes/${encodeURIComponent(node)}/reality-targets`, method: 'get' }))
}

// The node's Agent probes the candidates (host or host:port) and, unless
// includeDefaults is false, the built-in list; a run takes up to 90 s.
// Refusals carry error.code: node_offline, reality_probe_unsupported,
// probe_busy (409), invalid_params (400).
export async function probeKernelRealityTargets(node, { candidates = [], includeDefaults = true } = {}) {
  return unwrap(await v4({
    url: `/kernel/nodes/${encodeURIComponent(node)}/reality-targets/probe`,
    method: 'post',
    data: { candidates, include_defaults: includeDefaults },
    timeout: 120 * 1000
  }))
}

// Writes a target into one Reality protocol of the node: { previous,
// applied }. Refusals: target_not_probed (409, unless force),
// protocol_not_found (404), invalid_params (400).
export async function applyKernelRealityTarget(node, { protocolId, serverName, port = 443, force = false }) {
  return unwrap(await v4({
    url: `/kernel/nodes/${encodeURIComponent(node)}/reality-targets/apply`,
    method: 'post',
    data: { protocol_id: protocolId, server_name: serverName, port, force }
  }))
}

// Turns the node's automatic Reality target selection on or off; answers
// the auto state.
export async function setKernelRealityTargetAuto(node, enabled) {
  return unwrap(await v4({
    url: `/kernel/nodes/${encodeURIComponent(node)}/reality-targets/auto`,
    method: 'put',
    data: { enabled: Boolean(enabled) }
  }))
}

// A proxy node's exit policy, `node` is "proxy-<id>": { node_id,
// block_mainland (refuse mainland-China destinations, off by default),
// mainland_blocked_total, mainland_blocked_at }.
export async function getKernelNodeExitPolicy(node) {
  return unwrap(await v4({ url: `/kernel/nodes/${encodeURIComponent(node)}/exit-policy`, method: 'get' }))
}

export async function setKernelNodeExitPolicy(node, blockMainland) {
  return unwrap(await v4({
    url: `/kernel/nodes/${encodeURIComponent(node)}/exit-policy`,
    method: 'put',
    data: { block_mainland: Boolean(blockMainland) }
  }))
}

// A proxy node's temporary SOCKS5 proxies, `node` is "proxy-<id>": open ones
// as [{ id, listen, port, username, expires_at, created_by, created_at }],
// the soonest to end first. Opening answers the same with the password,
// which no later answer carries.
export async function listKernelNodeTemporaryProxies(node) {
  return unwrap(await v4({ url: `/kernel/nodes/${encodeURIComponent(node)}/temporary-proxies`, method: 'get' }))
}

export async function openKernelNodeTemporaryProxy(node, { listen, port, minutes }) {
  return unwrap(await v4({
    url: `/kernel/nodes/${encodeURIComponent(node)}/temporary-proxies`,
    method: 'post',
    data: { listen: String(listen || '').trim(), port: Number(port) || 0, minutes: Number(minutes) || 0 }
  }))
}

export async function closeKernelNodeTemporaryProxy(node, id) {
  return unwrap(await v4({
    url: `/kernel/nodes/${encodeURIComponent(node)}/temporary-proxies/${encodeURIComponent(id)}`,
    method: 'delete'
  }))
}

// Reachability by region (internal/reachprobe): { vantages: [{ node_id,
// region (domestic | overseas), capable }], nodes: [{ node_id, status (ok |
// region_unreachable | overseas_unreachable | unreachable | unknown),
// domestic, overseas: { reachable, vantages, probed_at } }] }.
export async function getKernelReach() {
  return unwrap(await v4({ url: '/kernel/reach', method: 'get' }))
}

// Replaces the vantages: [{ node_id, region }].
export async function setKernelReachVantages(vantages) {
  return unwrap(await v4({ url: '/kernel/reach/vantages', method: 'put', data: { vantages } }))
}

// A proxy node's entries (入口), `node` is "proxy-<id>": { node_id, entries:
// [{ id, label, kind (direct | nat | iwan), host, family (ipv4 | ipv6 |
// domain), port_map: [{ from, to, external }], enabled, sort, iwan_line_id }] }. A node with
// enabled entries is offered in subscriptions once per entry and protocol.
export async function getKernelNodeEntries(node) {
  return unwrap(await v4({ url: `/kernel/nodes/${encodeURIComponent(node)}/entries`, method: 'get' }))
}

// Replaces the node's entries with `entries` ([{ label, kind, host,
// port_map, enabled }], in order); an empty list removes them all.
// Refusals: invalid_request (400) with the reason, not_found (404).
export async function replaceKernelNodeEntries(node, entries) {
  return unwrap(await v4({
    url: `/kernel/nodes/${encodeURIComponent(node)}/entries`,
    method: 'put',
    data: { entries }
  }))
}

// A node's network settings, `node` is "proxy-<id>" or "forward-<id>": {
// interface, source_v4, gateway_v4, source_v6, gateway_v6, hop_port, region
// }. region is where the node is, a place key for the topology map. The
// network model's automatic egresses of the node leave by the interface
// (empty: the default route); its automatic hop ingress listens on hop_port
// (0: 24443), reached through a NAT entry whose port map covers it.
export async function getKernelNodeNetwork(node) {
  return unwrap(await v4({ url: `/kernel/nodes/${encodeURIComponent(node)}/network`, method: 'get' }))
}

// The network as lines (docs/design/network-lines): { snapshot: { devices:
// [{ ref, name, host, region, kernel }], uplinks, entries, transports,
// exits, lines: [{ id, name, enabled, show, port, chain: [{ devices }],
// exit, rules, protocol: { id, type, device, port }, targets, rate }],
// skipped }, forwards, differences }. A line's id is its forward route's,
// or protocol-<id> for a protocol served where its users connect.
export async function getKernelNetworkLines() {
  return unwrap(await v4({ url: '/kernel/network/lines', method: 'get' }))
}

// Lines (docs/design/network-lines, section 8). A draft is { name,
// enabled, show, port, l4, chain: [{ devices }], protocol_id | targets,
// revision (an update's) }: the first hop's devices are the entries, the
// last hop's device is the exit. Refusals: refused (422) with violations,
// revision_conflict (409), invalid_request (400). Answers { id }.
export async function createNetLine(draft) {
  return unwrap(await v5({ url: '/net/lines', method: 'post', data: draft }))
}

export async function updateNetLine(id, draft) {
  return unwrap(await v5({ url: `/net/lines/${encodeURIComponent(id)}`, method: 'put', data: draft }))
}

// Deletes the line and its subscription offer (super administrators).
export async function deleteNetLine(id) {
  return unwrap(await v5({ url: `/net/lines/${encodeURIComponent(id)}`, method: 'delete' }))
}

// Replaces the node's network settings and replans the routes through it.
// Refusals: invalid_request (400) with violations, not_found (404).
export async function setKernelNodeNetwork(node, settings) {
  return unwrap(await v4({
    url: `/kernel/nodes/${encodeURIComponent(node)}/network`,
    method: 'put',
    data: settings
  }))
}

// Panabit iWAN lines: { lines: [{ id, name, host, port, username, mtu,
// encrypt, entries }] }, never a password. An iwan node entry reaches its
// node through a line (iwan_line_id).
export async function listIWANLines() {
  return unwrap(await v4({ url: '/kernel/iwan-lines', method: 'get' }))
}

// Adds a line ({ name, host, port, username, password, mtu, encrypt }):
// { line }. Refusals: invalid_request (400) with the reason.
export async function createIWANLine(line) {
  return unwrap(await v4({ url: '/kernel/iwan-lines', method: 'post', data: line }))
}

// Changes a line; an empty password keeps the stored one: { line }.
export async function updateIWANLine(id, line) {
  return unwrap(await v4({ url: `/kernel/iwan-lines/${encodeURIComponent(id)}`, method: 'put', data: line }))
}

// Deletes a line; in_use (409) while node entries use it.
export async function deleteIWANLine(id) {
  return unwrap(await v4({ url: `/kernel/iwan-lines/${encodeURIComponent(id)}`, method: 'delete' }))
}

// A forward route in subscriptions (加入订阅, Phase 10): { route_id,
// route_name, published, display_name, protocol: { id, node_id, node_name,
// name, type, port } | null, entries: [{ node_ref, node_name, host, port }],
// reason: '' | no_protocol | paused | l4_mismatch | no_entry, message }.
export async function getRouteSubscription(routeId) {
  return unwrap(await v4({ url: `/kernel/forward-routes/${encodeURIComponent(routeId)}/subscription`, method: 'get' }))
}

// Publishes (published true) or withdraws the route; refusals are
// invalid_request (400) with the reason and not_found (404).
export async function setRouteSubscription(routeId, published, displayName = '') {
  return unwrap(await v4({
    url: `/kernel/forward-routes/${encodeURIComponent(routeId)}/subscription`,
    method: 'put',
    data: { published, display_name: displayName }
  }))
}

// One-command node onboarding: a single-use enrollment token bound to the
// node ("proxy-<id>" or "forward-<id>") and the install command for every
// mirror. Super administrators only; the token is shown once.
export async function createKernelAgentInstallToken(node, ttlSeconds) {
  const data = { node }
  if (ttlSeconds) data.ttl_seconds = ttlSeconds
  return unwrap(await v4({ url: '/kernel/agents/install-tokens', method: 'post', data }))
}

// What an install command needs from this Control, checked without a network
// call (any administrator): { ready, checks: [{ id, ok, level, message, fix }] }.
// `ready` is false while a check of level "error" fails; a failed "warning"
// does not block the command. Ids: public_url, panel_certificate, grpc,
// grpc_certificate, ca, agent_release, script_signature.
export async function getKernelInstallReadiness() {
  return unwrap(await v4({ url: '/kernel/agents/install-readiness', method: 'get' }))
}

// Node groups (5.0 node onboarding). A group's join token makes any machine
// that runs its install command a node of the group.
//
// The list answers { groups: [...] }: each group with its defaults,
// token_reset_at, token_expires_at, token_expired and nodes { live, pending }. Never a token.
export async function listKernelNodeGroups() {
  return unwrap(await v4({ url: '/kernel/node-groups', method: 'get' }))
}

// The first group of a panel needs no input: this creates the default group
// (默认设置，接入的节点保持干净，没有协议) when none exists and
// answers the first group otherwise: { group, created }. 409 ca_kek_missing
// without module_runtime.ca_kek.
export async function ensureKernelDefaultNodeGroup() {
  return unwrap(await v4({ url: '/kernel/node-groups/default', method: 'post' }))
}

// input: { name, max_nodes, require_approval,
// rate, tags, monthly_limit_bytes, reset_day, sort,
// token_expires_at }. Errors: 400 invalid_request
// (the message names the field), 409
// name_taken, 409 ca_kek_missing.
export async function createKernelNodeGroup(input) {
  return unwrap(await v4({ url: '/kernel/node-groups', method: 'post', data: input }))
}

// Replaces every field of the group but its token.
export async function updateKernelNodeGroup(id, input) {
  return unwrap(await v4({ url: `/kernel/node-groups/${encodeURIComponent(id)}`, method: 'put', data: input }))
}

// 409 node_group_in_use while the group has live nodes.
export async function deleteKernelNodeGroup(id) {
  return unwrap(await v4({ url: `/kernel/node-groups/${encodeURIComponent(id)}`, method: 'delete' }))
}

// The group's install commands (one per download source), join token, expiry
// and the uninstall command. Super administrators only (403
// super_admin_required); every read is audited.
export async function getKernelNodeGroupCommand(id) {
  return unwrap(await v4({ url: `/kernel/node-groups/${encodeURIComponent(id)}/command`, method: 'get' }))
}

// Replaces the group's token: every earlier command stops working. Super
// administrators only.
export async function resetKernelNodeGroupToken(id) {
  return unwrap(await v4({ url: `/kernel/node-groups/${encodeURIComponent(id)}/reset-token`, method: 'post' }))
}

// Put nodes (proxy-<id>, forward-<id>) into a node group, or take them out of
// every group with groupId null. The group's join defaults are not applied.
// Answers { group_id, nodes }.
export async function moveKernelNodesToGroup(nodes, groupId) {
  return unwrap(await v4({ url: '/kernel/node-groups/move', method: 'post', data: { nodes, group_id: groupId } }))
}

// The group's live nodes, newest first: { nodes: [{ id, node, kind, name,
// host, approval, online, last_seen, agent_version, created_at }] }.
export async function getKernelNodeGroupNodes(id) {
  return unwrap(await v4({ url: `/kernel/node-groups/${encodeURIComponent(id)}/nodes`, method: 'get' }))
}

// Approve or reject a node that joined a group requiring approval. `node` is
// "proxy-<id>" or "forward-<id>". 409 node_not_pending for any other node.
export async function approveKernelNode(node) {
  return unwrap(await v4({ url: `/kernel/nodes/${encodeURIComponent(node)}/approve`, method: 'post' }))
}

export async function rejectKernelNode(node) {
  return unwrap(await v4({ url: `/kernel/nodes/${encodeURIComponent(node)}/reject`, method: 'post' }))
}

// The console's node list: GET /api/v2/admin/nodes' rows (same query: page,
// page_size, search, status, group_id, sort, order) with each node's
// `approval` (approved, pending or rejected), `node_group_id` and
// `node_group_name`; `approval` and `node_group_id` also filter. Answers
// { total, list }.
export async function getKernelAdminNodes(params = {}) {
  const config = { url: '/admin/nodes', method: 'get' }
  if (Object.keys(params).length) config.params = params
  return unwrap(await v4(config))
}

// Rotate a node's Agent credentials (administrators with the super
// administrator right only). Revokes every Agent certificate, enrollment and
// forward link certificate of the node and issues a fresh single-use
// `anixagt_` credential, valid for `ttlSeconds` (60 to 604800, default 3600). `reason` (at most 200 characters) goes to the audit entry.
// The answer carries the credential once ({ node, revoked, enrollment,
// expires_at, credential }) with Cache-Control: no-store: the
// caller keeps it only as long as it shows it and never writes it anywhere.
// Refusals: 400 invalid_request, 403 super_admin_required, 404 node_not_found,
// 409 node_disabled / agent_pki_disabled.
// A node's Agent certificate lifetime in days (7 to 90), for machines that are
// offline for long periods; it takes effect at the next renewal.
export async function setKernelAgentCertificateLifetime({ node, days }) {
  return unwrap(await v4({ url: '/kernel/agents/certificate-lifetime', method: 'put', data: { node, days: Number(days) } }))
}

export async function rotateKernelAgentCredentials({ node, ttlSeconds, reason = '' }) {
  const data = { node }
  if (ttlSeconds) data.ttl_seconds = ttlSeconds
  const why = String(reason ?? '').trim()
  if (why) data.reason = why
  return unwrap(await v4({ url: '/kernel/agents/rotate-credentials', method: 'post', data, timeout: 30_000 }))
}

// One proxy node's traffic over time (administrators, v4), for the node page's
// chart: { node_id, granularity, since_unix_ms, until_unix_ms, points:
// [{ start_unix_ms, up_bytes, down_bytes }], total: { up_bytes, down_bytes } },
// ascending, buckets without traffic as zeros. `hour` (UTC hours, from the raw
// traffic log; at most 720 buckets) or `day` (the Control host's calendar
// days, from the daily statistics; at most 366). `since` / `until` are Unix
// milliseconds, rounded out to whole buckets; a longer window is 400
// invalid_request and an unknown node 404 not_found.
export async function getKernelNodeTraffic(nodeId, { granularity, since, until } = {}) {
  const params = {}
  if (granularity) params.granularity = granularity
  if (since !== undefined && since !== null) params.since = since
  if (until !== undefined && until !== null) params.until = until
  const config = { url: `/kernel/nodes/${encodeURIComponent(nodeId)}/traffic`, method: 'get' }
  if (Object.keys(params).length) config.params = params
  return unwrap(await v4(config))
}

// Admin API tokens (docs/reference/admin-api-tokens.md): an administrator's
// personal access tokens for automation. All three routes need the signed-in
// session, which the console always has.
//
// List: the caller's active tokens, `includeInactive` adds revoked and expired
// ones; a super administrator may pass `all` (everyone's) or `userId` (one
// administrator's), anyone else gets 403 super_admin_required. Rows are
// { id, user_id, name, scope, hint, expires_at, last_used_at, last_used_ip,
// created_at, revoked_at, revoke_reason }, never a secret.
export async function listKernelApiTokens({ all = false, userId, includeInactive = false } = {}) {
  const params = {}
  if (includeInactive) params.include_inactive = true
  if (all) params.all = true
  else if (userId) params.user_id = userId
  const config = { url: '/kernel/api-tokens', method: 'get' }
  if (Object.keys(params).length) config.params = params
  return unwrap(await v4(config))
}

// Create: `name` (1 to 100 characters), `scope` ('read' or 'admin') and
// optional `expiresInDays` (1 to 730; none or 0 never expires). The answer is
// { token, api_token } with Cache-Control: no-store: `token` is the `anixadm_`
// secret, shown once, and the caller keeps it only as long as it shows it and
// never writes it anywhere. The request is marked `sensitive`
// (utils/request.js), so a failed one logs no body. Refusals: 400
// invalid_request, 403 step_up_sign_in_stale (the sign-in is older than 10
// minutes), not_an_administrator, 409 too_many_tokens (25 active).
export async function createKernelApiToken({ name, scope, expiresInDays }) {
  const data = { name: String(name ?? '').trim(), scope }
  if (expiresInDays) data.expires_in_days = expiresInDays
  return unwrap(await v4({ url: '/kernel/api-tokens', method: 'post', data, timeout: 30_000, sensitive: true }))
}

// Revoke: ends a token at once. The owner revokes their own, a super
// administrator anyone's; a token that is not yours or does not exist is 404.
// The answer is { api_token, changed } (changed false: it was revoked already).
export async function revokeKernelApiToken(id) {
  return unwrap(await v4({ url: `/kernel/api-tokens/${encodeURIComponent(id)}`, method: 'delete' }))
}

// The certificates Control serves itself (GET /api/v5/panel/status, any
// administrator): { certificate: { mode (acme|files|external), state
// (not_configured|pending|valid|failed), domain, grpc_name, certificates:
// [{ name, roles, source, state, serving (acme|file|self_signed),
// publicly_trusted, not_after, renew_at, renewal_failing, last_error,
// problem, fix, next_attempt_at }] } }.
export async function getPanelStatus() {
  return unwrap(await v5({ url: '/panel/status', method: 'get' }))
}

// The options of 系统设置 (GET /api/v5/settings/catalog, any administrator):
// { items: [{ key, section (general|data), kind (domains|switch|choice|link),
// choices, min, max, default, value, link, sensitive }] }.
export async function getSettingsCatalog() {
  return unwrap(await v5({ url: '/settings/catalog', method: 'get' }))
}

// Asks Control to request the failing certificates again now, within its
// limit of three requests per name and hour. Answers { retry: { retrying,
// waiting, healthy }, certificate }.
export async function retryPanelCertificates() {
  return unwrap(await v5({ url: '/panel/certificates/retry', method: 'post' }))
}

// The panel's backups (GET /api/v5/backups, any administrator): { supported,
// reason (why not, on PostgreSQL), backups: [{ id, file, type
// (daily|pre-migration|manual|verify), size, sha256, created_at, verified_at,
// verify_status (pending|passed|failed), verify_error, program_version,
// schema_version }], summary: { last_verified (a backup or null), stale,
// stale_after_hours, next_daily_at, directory }, retention: { daily, weekly,
// pre_migration_days, manual, verify } }.
export async function getPanelBackups() {
  return unwrap(await v5({ url: '/backups', method: 'get' }))
}

// Back up now: a manual bundle (POST /api/v5/backups, any administrator).
// Answers { backup } pending verification, which follows in the background.
// 409 backups_need_sqlite or backup_in_progress.
export async function createPanelBackup() {
  return unwrap(await v5({ url: '/backups', method: 'post', timeout: 300_000 }))
}

// Downloads a bundle (GET /api/v5/backups/:id/download). It holds the root
// key: a super administrator only (403 super_admin_required), and audited.
// Answers { blob, filename }.
export async function downloadPanelBackup(id) {
  const response = await v5({
    url: `/backups/${encodeURIComponent(id)}/download`, method: 'get', responseType: 'blob', rawResponse: true, timeout: 0
  })
  const disposition = String(response?.headers?.['content-disposition'] || '')
  const match = /filename="([^"]+)"/.exec(disposition)
  return { blob: response.data, filename: match ? match[1] : `backup-${id}.tar` }
}

// Egress routes: domains a proxy node's users open that leave through
// another proxy node. { routes: [{ id, name, source_node, exit_node (each
// { id, name, host, exists }), exit_host, relay_port, method, domains,
// enabled, source_state, exit_state (each { state: applied | pending |
// failed, error? }) }] }. Never the relay key.
export async function listKernelEgressRoutes() {
  return unwrap(await v4({ url: '/kernel/egress-routes', method: 'get' }))
}

// input: { name, source_node_id, exit_node_id, exit_host, relay_port,
// domains: [], enabled }. Errors: 400 invalid_request (the message names the
// field), 409 port_taken.
export async function createKernelEgressRoute(input) {
  return unwrap(await v4({ url: '/kernel/egress-routes', method: 'post', data: input }))
}

// Replaces every field; rotate_key: true replaces the relay key too.
export async function updateKernelEgressRoute(id, input) {
  return unwrap(await v4({ url: `/kernel/egress-routes/${encodeURIComponent(id)}`, method: 'put', data: input }))
}

export async function deleteKernelEgressRoute(id) {
  return unwrap(await v4({ url: `/kernel/egress-routes/${encodeURIComponent(id)}`, method: 'delete' }))
}

// Cross-border standby channels (过境应急): public-protocol channels of each
// cross-border transport. { links: [{ transport_id, from, to, pairs,
// skipped?, active_tier: reality | xhttp | off, ready: [], channels: [{ id,
// tier, source_node_id, exit_node_id, exit_host, relay_port,
// reality_server_name?, reality_dest?, reality_public_key?, xhttp_domain?,
// xhttp_path?, ready, active, activated_at }] }], stale: [] }. Never a uuid
// or private key.
export async function getKernelStandby() {
  return unwrap(await v4({ url: '/kernel/network/standby', method: 'get' }))
}

// input: { transports: [], reality_server_name, reality_dest, xhttp_domains:
// { "<exit node id>": domain }, exit_hosts: { ... } }.
export async function prepareKernelStandby(input) {
  return unwrap(await v4({ url: '/kernel/network/standby/prepare', method: 'post', data: input }))
}

// input: { transports: [] | all: true, tier: reality | xhttp | off }.
// Errors: 409 not_ready when a transport has no ready channel of the tier.
export async function switchKernelStandby(input) {
  return unwrap(await v4({ url: '/kernel/network/standby/switch', method: 'post', data: input }))
}

// Reverse proxies: HTTP(S) sites on entry nodes, routes by path to
// upstreams. { reverse_proxies: [{ id, name, enabled, entries, via,
// listen_port, http_port, sites: [{ hosts, routes: [{ path, strip_prefix,
// host_header, host, headers, upstreams: [{ host, port, weight }], balance,
// health }] }], tls_mode, has_certificate, certificate_names,
// certificate_not_after, pending, status: [{ node, id, state, detail,
// up_bytes, down_bytes, upstreams }] }] }. Never the private key.
export async function listReverseProxies() {
  return unwrap(await v4({ url: '/kernel/reverse-proxies', method: 'get' }))
}

// input: { name, enabled, entries: ['proxy-1'], via: [], listen_port,
// http_port, sites, tls_mode: none | manual, certificate_pem,
// private_key_pem }. An update with both PEMs empty keeps the stored
// certificate. Errors: 400 invalid_request, 409 kek_required.
export async function createReverseProxy(input) {
  return unwrap(await v4({ url: '/kernel/reverse-proxies', method: 'post', data: input }))
}

export async function updateReverseProxy(id, input) {
  return unwrap(await v4({ url: `/kernel/reverse-proxies/${encodeURIComponent(id)}`, method: 'put', data: input }))
}

export async function deleteReverseProxy(id) {
  return unwrap(await v4({ url: `/kernel/reverse-proxies/${encodeURIComponent(id)}`, method: 'delete' }))
}

// The device network model (/api/v4/kernel/network): { revision, document:
// { lines, ingresses, egresses, transports, paths }, pending, devices }.
export async function getNetworkModel() {
  return unwrap(await v4({ url: '/kernel/network', method: 'get' }))
}

// Feature licensing (internal/entitlement), off by default.
// Only the feature 'anx' exists. GET answers { feature, enabled, require,
// trial_days, plan_ids ([] = every plan), ca (hex, '' without a root key),
// root_key, devices: { total, seated, revoked }, validity_days,
// seat_window_days, max_trial_days }; PUT takes the fields to change and
// answers the same.
export async function getKernelEntitlement(feature = 'anx') {
  return unwrap(await v4({ url: `/kernel/entitlements/${encodeURIComponent(feature)}`, method: 'get' }))
}

export async function setKernelEntitlement(patch, feature = 'anx') {
  return unwrap(await v4({ url: `/kernel/entitlements/${encodeURIComponent(feature)}`, method: 'put', data: patch }))
}

// The devices that asked for a license, newest activity first: { items: [{ id,
// user_id, email, device_id, alg, trial, not_after, revoked, revoked_at,
// created_at, last_seen_at, seated }], total, page, page_size } (times in Unix
// seconds).
export async function listKernelEntitlementDevices({ userId, page = 1, pageSize = 20 } = {}, feature = 'anx') {
  const params = { page, page_size: pageSize }
  if (userId) params.user_id = userId
  return unwrap(await v4({ url: `/kernel/entitlements/${encodeURIComponent(feature)}/devices`, method: 'get', params }))
}

// Revoke or restore one device (its row id): { device, changed }.
export async function setKernelEntitlementDeviceRevoked(id, revoked, feature = 'anx') {
  const action = revoked ? 'revoke' : 'restore'
  return unwrap(await v4({ url: `/kernel/entitlements/${encodeURIComponent(feature)}/devices/${encodeURIComponent(id)}/${action}`, method: 'post' }))
}

// Intranet mesh (组网): the regions in order, each with its members
// [{ id, node_ref, address, home, boundary, node_name, node_host, status,
// status_received_at }]. Every call answers 404 feature_disabled while the
// mesh is not available in this build.
export async function listKernelMeshRegions() {
  return unwrap(await v4({ url: '/kernel/mesh/regions', method: 'get' }))
}

export async function rotateKernelMeshRegionSecret(id) {
  return unwrap(await v4({ url: `/kernel/mesh/regions/${encodeURIComponent(id)}/rotate-secret`, method: 'post' }))
}

export async function saveKernelMeshRegion(id, { code, name, cidr, enabled, sort }) {
  const data = { code: String(code || '').trim(), name: String(name || '').trim(), cidr: String(cidr || '').trim(), enabled: Boolean(enabled), sort: Number(sort) || 0 }
  return unwrap(await v4(id ? { url: `/kernel/mesh/regions/${encodeURIComponent(id)}`, method: 'put', data } : { url: '/kernel/mesh/regions', method: 'post', data }))
}

export async function deleteKernelMeshRegion(id) {
  return unwrap(await v4({ url: `/kernel/mesh/regions/${encodeURIComponent(id)}`, method: 'delete' }))
}

export async function addKernelMeshMember(regionId, { node, boundary }) {
  return unwrap(await v4({ url: `/kernel/mesh/regions/${encodeURIComponent(regionId)}/members`, method: 'post', data: { node, boundary: Boolean(boundary) } }))
}

// Moves the node to region_id (0 keeps its region) and sets whether it is
// a boundary node; `id` is its home membership.
export async function updateKernelMeshMember(id, { regionId, boundary }) {
  return unwrap(await v4({ url: `/kernel/mesh/members/${encodeURIComponent(id)}`, method: 'put', data: { region_id: Number(regionId) || 0, boundary: Boolean(boundary) } }))
}

export async function removeKernelMeshMember(id) {
  return unwrap(await v4({ url: `/kernel/mesh/members/${encodeURIComponent(id)}`, method: 'delete' }))
}

// The mesh's addresses and names: the settings and device pools, the
// personal devices, the host groups and published names, the intranet name
// list and the region changes.
const meshPath = (...parts) => '/kernel/mesh/' + parts.map(part => encodeURIComponent(part)).join('/')

export async function getKernelMeshSummary() {
  return unwrap(await v4({ url: meshPath('summary'), method: 'get' }))
}

export async function saveKernelMeshSettings({ nameSuffix, hostGroupSupernet, hostGroupPrefix, reservedRanges, responderPort, transitionPort, preferredRegion }) {
  return unwrap(await v4({
    url: meshPath('settings'),
    method: 'put',
    data: {
      name_suffix: String(nameSuffix || '').trim(),
      host_group_supernet: String(hostGroupSupernet || '').trim(),
      host_group_prefix: Number(hostGroupPrefix) || 0,
      reserved_ranges: (reservedRanges || []).map(item => String(item).trim()).filter(Boolean),
      // The panel always sends both ports; 0 is the default. A request body
      // without a port keeps the saved one.
      responder_port: Number(responderPort) || 0,
      transition_port: Number(transitionPort) || 0,
      preferred_region: String(preferredRegion || '').trim()
    }
  }))
}

export async function listKernelMeshLocalLegacy(nodeRef) {
  return unwrap(await v4({ url: meshPath('nodes', nodeRef, 'local-legacy'), method: 'get' }))
}

export async function addKernelMeshLocalLegacy(nodeRef, name) {
  return unwrap(await v4({ url: meshPath('nodes', nodeRef, 'local-legacy'), method: 'post', data: { name: String(name || '') } }))
}

export async function removeKernelMeshLocalLegacy(nodeRef, id) {
  return unwrap(await v4({ url: meshPath('nodes', nodeRef, 'local-legacy', id), method: 'delete' }))
}

export async function listKernelMeshDevices() {
  return unwrap(await v4({ url: meshPath('devices'), method: 'get' }))
}

export async function createKernelMeshDevice(regionId, { hostname, deviceKey }) {
  return unwrap(await v4({ url: meshPath('regions', regionId, 'devices'), method: 'post', data: { hostname: String(hostname || '').trim(), device_key: String(deviceKey || '').trim() } }))
}

export async function updateKernelMeshDevice(id, { hostname, deviceKey }) {
  return unwrap(await v4({ url: meshPath('devices', id), method: 'put', data: { hostname: String(hostname || '').trim(), device_key: String(deviceKey || '').trim() } }))
}

export async function deleteKernelMeshDevice(id) {
  return unwrap(await v4({ url: meshPath('devices', id), method: 'delete' }))
}

export async function moveKernelMeshDevice(id, regionId) {
  return unwrap(await v4({ url: meshPath('devices', id, 'move'), method: 'post', data: { region_id: Number(regionId) || 0 } }))
}

export async function assignKernelMeshDeviceAddress(id) {
  return unwrap(await v4({ url: meshPath('devices', id, 'address'), method: 'post' }))
}

// The local subnets a full node without an Agent advertises, as confirmed
// by an administrator.
export async function setKernelMeshDeviceSubnets(id, subnets) {
  return unwrap(await v4({ url: meshPath('devices', id, 'subnets'), method: 'put', data: { subnets: (subnets || []).map(subnet => String(subnet).trim()).filter(Boolean) } }))
}

// A full node's own request for other subnets (R35): approving repeats the
// requested list as shown, rejecting keeps the confirmed subnets.
export async function approveKernelMeshDeviceSubnets(id, subnets) {
  return unwrap(await v4({ url: meshPath('devices', id, 'subnet-request', 'approve'), method: 'post', data: { subnets: subnets || [] } }))
}

export async function rejectKernelMeshDeviceSubnets(id) {
  return unwrap(await v4({ url: meshPath('devices', id, 'subnet-request'), method: 'delete' }))
}

// Devices without an Agent: one-time enrollment credentials (the token is
// answered only when issued) and revoking an enrolled device's token.
export async function listKernelMeshEnrollments() {
  return unwrap(await v4({ url: meshPath('enrollments'), method: 'get' }))
}

export async function createKernelMeshEnrollment({ regionId, hostname, hours, deviceId, role, address }) {
  const data = { region_id: Number(regionId) || 0, hostname: String(hostname || '').trim(), hours: Number(hours) || 0, device_id: Number(deviceId) || 0 }
  if (!data.device_id && role === 'full') Object.assign(data, { role: 'full', address: String(address || '').trim() })
  return unwrap(await v4({ url: meshPath('enrollments'), method: 'post', data }))
}

export async function deleteKernelMeshEnrollment(id) {
  return unwrap(await v4({ url: meshPath('enrollments', id), method: 'delete' }))
}

export async function revokeKernelMeshDevice(id) {
  return unwrap(await v4({ url: meshPath('devices', id, 'revoke'), method: 'post' }))
}

export async function listKernelMeshHostGroups() {
  return unwrap(await v4({ url: meshPath('host-groups'), method: 'get' }))
}

export async function saveKernelMeshHostGroup(id, { name, segment, gateway, standby }) {
  const data = { name: String(name || '').trim(), segment: String(segment || '').trim(), gateway: gateway || '', standby: standby || '' }
  return unwrap(await v4(id ? { url: meshPath('host-groups', id), method: 'put', data } : { url: meshPath('host-groups'), method: 'post', data }))
}

export async function deleteKernelMeshHostGroup(id) {
  return unwrap(await v4({ url: meshPath('host-groups', id), method: 'delete' }))
}

// External network bridges (R36): a node advertises chosen addresses of
// another overlay network in its home region to the sources it allows
// (node:<node>, device:<id>, host_group:<id>).
export async function listKernelMeshBridges() {
  return unwrap(await v4({ url: meshPath('bridges'), method: 'get' }))
}

export async function saveKernelMeshBridge(id, { node, iface, routes, allow }) {
  const data = {
    node: node || '',
    interface: String(iface || '').trim(),
    routes: (routes || []).map(route => String(route).trim()).filter(Boolean),
    allow: allow || []
  }
  return unwrap(await v4(id ? { url: meshPath('bridges', id), method: 'put', data } : { url: meshPath('bridges'), method: 'post', data }))
}

export async function deleteKernelMeshBridge(id) {
  return unwrap(await v4({ url: meshPath('bridges', id), method: 'delete' }))
}

// Legacy networks: networks of the previous implementation registered for a
// migration (code, name, network key, listen port, mode, range, business subnets, peers)
// and the mesh nodes that bridge them. The network key is only sent: an empty
// secret on an edit keeps it, and no answer carries it.
export async function listKernelMeshLegacyNetworks() {
  return unwrap(await v4({ url: meshPath('legacy-networks'), method: 'get' }))
}

export async function saveKernelMeshLegacyNetwork(id, { code, name, secret, listen_port, secure_mode, cipher, cidr, subnets, peers }) {
  const data = {
    code: String(code || '').trim(),
    name: String(name ?? ''),
    secret: String(secret ?? ''),
    listen_port: Number(listen_port) || 0,
    secure_mode: Boolean(secure_mode),
    cipher: cipher || '',
    cidr: String(cidr || '').trim(),
    subnets: (subnets || []).map(subnet => String(subnet).trim()).filter(Boolean),
    peers: (peers || []).map(peer => String(peer).trim()).filter(Boolean)
  }
  return unwrap(await v4(id ? { url: meshPath('legacy-networks', id), method: 'put', data } : { url: meshPath('legacy-networks'), method: 'post', data }))
}

export async function deleteKernelMeshLegacyNetwork(id) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id), method: 'delete' }))
}

export async function addKernelMeshLegacyBridge(id, { node, address }) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'bridges'), method: 'post', data: { node: node || '', address: String(address || '').trim() } }))
}

export async function removeKernelMeshLegacyBridge(id, bridgeId) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'bridges', bridgeId), method: 'delete' }))
}

// The delivery set of a legacy network: the nodes that get its item without
// bridging it. There is no removal; a node leaves by migrating out.
export async function listKernelMeshLegacyMembers(id) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'members'), method: 'get' }))
}

// entries: [{ node_ref, address }].
export async function addKernelMeshLegacyMembers(id, entries) {
  const members = (entries || []).map(entry => ({ node_ref: String(entry.node_ref || '').trim(), address: String(entry.address || '').trim() }))
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'members'), method: 'post', data: { members } }))
}

// address (optional, one node only): the node's address in the legacy network
// when it is not a member yet and keeps a local network of the same name.
export async function migrateOutKernelMeshLegacyMembers(id, nodeRefs, address = '') {
  const refs = (nodeRefs || []).map(ref => String(ref).trim())
  const data = address && refs.length === 1 ? { members: [{ node_ref: refs[0], address: String(address).trim() }] } : { node_refs: refs }
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'members', 'migrate-out'), method: 'post', data }))
}

// Takes members out of a replacing phase that does not end; the item stays delivered.
export async function cancelReplaceKernelMeshLegacyMembers(id, nodeRefs) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'members', 'cancel-replace'), method: 'post', data: { node_refs: (nodeRefs || []).map(ref => String(ref).trim()) } }))
}

// The migration progress counted from the Agents' reports.
export async function getKernelMeshLegacyProgress(id) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'progress'), method: 'get' }))
}

// The decommissioning of a legacy network: the conditions and the 24 hours,
// the members seen, the offline nodes and, while withdrawing, the nodes that
// have not confirmed yet.
export async function getKernelMeshLegacyDecommission(id) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'decommission'), method: 'get' }))
}

export async function decommissionKernelMeshLegacyNetwork(id) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'decommission'), method: 'post', data: { confirm: true } }))
}

export async function cancelKernelMeshLegacyDecommission(id) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'decommission', 'cancel'), method: 'post' }))
}

// Stops waiting for nodes of the confirmation set (the key is deleted when none
// is left pending; the nodes may still run the network).
export async function dropKernelMeshLegacyDecommissionNodes(id, nodeRefs) {
  return unwrap(await v4({ url: meshPath('legacy-networks', id, 'decommission', 'drop-nodes'), method: 'post', data: { node_refs: nodeRefs, confirm: true } }))
}

// Custom paths: for one source member (node:<node>, device:<id> of a full
// node), the path to a peer (node:<node>, device:<id>) or to a subnet
// (CIDR) through 1 to 6 waypoints in order. The source never changes.
export async function listKernelMeshPaths() {
  return unwrap(await v4({ url: meshPath('paths'), method: 'get' }))
}

export async function saveKernelMeshPath(id, { source, target, via }) {
  const data = {
    source: source || '',
    target: String(target || '').trim(),
    via: (via || []).map(entry => String(entry).trim()).filter(Boolean)
  }
  return unwrap(await v4(id ? { url: meshPath('paths', id), method: 'put', data } : { url: meshPath('paths'), method: 'post', data }))
}

export async function deleteKernelMeshPath(id) {
  return unwrap(await v4({ url: meshPath('paths', id), method: 'delete' }))
}

export async function listKernelMeshDeviceNames() {
  return unwrap(await v4({ url: meshPath('device-names'), method: 'get' }))
}

// A published name: hostGroupId for a host of a host group, or gateway for
// a device of the gateway's local network.
export async function saveKernelMeshDeviceName(id, { gateway, hostGroupId, name, address }) {
  const data = { gateway: gateway || '', host_group_id: Number(hostGroupId) || 0, name: String(name || '').trim(), address: String(address || '').trim() }
  return unwrap(await v4(id ? { url: meshPath('device-names', id), method: 'put', data } : { url: meshPath('device-names'), method: 'post', data }))
}

export async function deleteKernelMeshDeviceName(id) {
  return unwrap(await v4({ url: meshPath('device-names', id), method: 'delete' }))
}

export async function getKernelMeshNames() {
  return unwrap(await v4({ url: meshPath('names'), method: 'get' }))
}

export async function listKernelMeshChanges(status = '') {
  return unwrap(await v4({ url: meshPath('changes'), method: 'get', params: status ? { status } : {} }))
}

export async function decideKernelMeshChange(id, approve, note = '') {
  return unwrap(await v4({ url: meshPath('changes', id, approve ? 'approve' : 'reject'), method: 'post', data: { note: String(note || '').trim() } }))
}
