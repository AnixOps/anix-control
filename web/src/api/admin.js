import request from '@/utils/request'

export function getDashboard(refresh = false) {
  return request({
    url: '/admin/dashboard',
    method: 'get',
    params: refresh ? { refresh: 'true' } : {}
  })
}

export function getTrafficHourly(hours = 24, userId = 0) {
  const params = { hours }
  if (userId) params.user_id = userId
  return request({
    url: '/admin/traffic/hourly',
    method: 'get',
    params
  })
}

export function getUserTrafficRanking(hours = 24, limit = 20, includeZeroUsers = false) {
  return request({
    url: '/admin/traffic/user-ranking',
    method: 'get',
    params: { hours, limit, include_zero_users: includeZeroUsers ? 'true' : undefined }
  })
}

export function getSystemInfo() {
  return request({
    url: '/admin/system/info',
    method: 'get'
  })
}

export function createUser(data) {
  return request({
    url: '/admin/users',
    method: 'post',
    data
  })
}

export function getUserList(params) {
  return request({
    url: '/admin/users',
    method: 'get',
    params
  })
}

// The user list shows no subscription token: read it, with the rest of the
// user's row, from the user detail.
export function getAdminUser(id) {
  return request({
    url: `/admin/users/${id}`,
    method: 'get'
  })
}

export function getUserStats() {
  return request({
    url: '/admin/users/stats',
    method: 'get'
  })
}

export function updateUser(id, data) {
  return request({
    url: `/admin/users/${id}`,
    method: 'put',
    data
  })
}

export function banUser(id) {
  return request({
    url: `/admin/users/${id}/ban`,
    method: 'post'
  })
}

export function unbanUser(id) {
  return request({
    url: `/admin/users/${id}/unban`,
    method: 'post'
  })
}

export function resetUserTraffic(id) {
  return request({
    url: '/user/reset',
    method: 'post',
    data: {
      id,
      type: 1
    }
  })
}

export function resetUserSubscribe(id) {
  return request({
    url: `/admin/users/${id}/reset-subscribe`,
    method: 'post'
  })
}

export function resetUserNodeCredentials(id) {
  return request({
    url: `/admin/users/${id}/reset-node-credentials`,
    method: 'post'
  })
}

export function getOrderList(params) {
  return request({
    url: '/admin/orders',
    method: 'get',
    params
  })
}

export function getOrderStats() {
  return request({
    url: '/admin/orders/stats',
    method: 'get'
  })
}

export function markOrderPaid(id) {
  return request({
    url: `/admin/orders/${id}/paid`,
    method: 'post'
  })
}

export function cancelOrder(id) {
  return request({
    url: `/admin/orders/${id}/cancel`,
    method: 'post'
  })
}

export function getNodes(params) {
  return request({
    url: '/admin/nodes',
    method: 'get',
    params
  })
}

// One node with its protocols (the node detail page, UI U7).
export function getNode(id) {
  return request({
    url: `/admin/nodes/${id}`,
    method: 'get'
  })
}

export function getNodeStats() {
  return request({
    url: '/admin/nodes/stats',
    method: 'get'
  })
}

export function getNodeLogs(id, params) {
  return request({
    url: `/admin/nodes/${id}/logs`,
    method: 'get',
    params
  })
}

// A node's hosting view, GET /api/v4/admin/nodes/:id/hosting.
export async function getNodeHosting(id) {
  return dataOf(await adminV4({ url: `/admin/nodes/${id}/hosting`, method: 'get' }))
}

export function updateNode(id, data) {
  return request({
    url: `/admin/nodes/${id}`,
    method: 'put',
    data
  })
}

export function deleteNode(id) {
  return request({
    url: `/admin/nodes/${id}`,
    method: 'delete'
  })
}

export function syncNodeProtocol(id) {
  return request({
    url: `/admin/nodes/${id}/sync`,
    method: 'post'
  })
}

export function getNodeProtocols(nodeId) {
  return request({
    url: `/admin/nodes/${nodeId}/protocols`,
    method: 'get'
  })
}

export function createNodeProtocol(nodeId, data) {
  return request({
    url: `/admin/nodes/${nodeId}/protocols`,
    method: 'post',
    data
  })
}

export function updateNodeProtocol(nodeId, protocolId, data) {
  return request({
    url: `/admin/nodes/${nodeId}/protocols/${protocolId}`,
    method: 'put',
    data
  })
}

export function deleteNodeProtocol(nodeId, protocolId) {
  return request({
    url: `/admin/nodes/${nodeId}/protocols/${protocolId}`,
    method: 'delete'
  })
}

export function getProtocolTemplates() {
  return request({
    url: '/admin/protocol-templates',
    method: 'get'
  })
}

export function generateWireGuardKeypair() {
  return request({
    url: '/admin/wireguard/keypair',
    method: 'post'
  })
}

export function getSubscriptionGroups() {
  return request({
    url: '/admin/subscription/groups',
    method: 'get'
  })
}

export function createSubscriptionGroup(data) {
  return request({
    url: '/admin/subscription/groups',
    method: 'post',
    data
  })
}

export function updateSubscriptionGroup(id, data) {
  return request({
    url: `/admin/subscription/groups/${id}`,
    method: 'put',
    data
  })
}

export function deleteSubscriptionGroup(id) {
  return request({
    url: `/admin/subscription/groups/${id}`,
    method: 'delete'
  })
}

export function getSubscriptionTemplates(groupId) {
  return request({
    url: `/admin/subscription/groups/${groupId}/templates`,
    method: 'get'
  })
}

export function getSubscriptionProtocols(groupId) {
  return request({
    url: `/admin/subscription/groups/${groupId}/protocols`,
    method: 'get'
  })
}

export function updateGroupProtocols(groupId, protocolIds) {
  return request({
    url: `/admin/subscription/groups/${groupId}/protocols`,
    method: 'post',
    data: { protocol_ids: protocolIds }
  })
}

export function getAvailableProtocols() {
  return request({
    url: '/admin/subscription/protocols/available',
    method: 'get'
  })
}

export function createSubscriptionTemplate(groupId, data) {
  return request({
    url: `/admin/subscription/groups/${groupId}/templates`,
    method: 'post',
    data
  })
}

export function updateSubscriptionTemplate(id, data) {
  return request({
    url: `/admin/subscription/templates/${id}`,
    method: 'put',
    data
  })
}

export function deleteSubscriptionTemplate(id) {
  return request({
    url: `/admin/subscription/templates/${id}`,
    method: 'delete'
  })
}

export function previewSubscription(data) {
  return request({
    url: '/admin/subscription/preview',
    method: 'post',
    data
  })
}

export function getSubscriptionStats() {
  return request({
    url: '/admin/subscription/stats',
    method: 'get'
  })
}

export function getPlans() {
  return request({
    url: '/admin/plans',
    method: 'get'
  })
}

export function createPlan(data) {
  return request({
    url: '/admin/plans',
    method: 'post',
    data
  })
}

export function updatePlan(id, data) {
  return request({
    url: `/admin/plans/${id}`,
    method: 'put',
    data
  })
}

export function deletePlan(id) {
  return request({
    url: `/admin/plans/${id}`,
    method: 'delete'
  })
}

export function assignPlanToUser(id, data) {
  return request({
    url: `/admin/plans/${id}/assign`,
    method: 'post',
    data
  })
}

export function getPlanGroups(planId) {
  return request({
    url: `/admin/subscription/plans/${planId}/groups`,
    method: 'get'
  })
}

export function addGroupToPlan(planId, groupId) {
  return request({
    url: `/admin/subscription/plans/${planId}/groups`,
    method: 'post',
    data: { group_id: groupId }
  })
}

export function removeGroupFromPlan(planId, groupId) {
  return request({
    url: `/admin/subscription/plans/${planId}/groups/${groupId}`,
    method: 'delete'
  })
}

export function getTickets(params) {
  return request({
    url: '/admin/ticket',
    method: 'get',
    params
  })
}

export function replyTicket(data) {
  return request({
    url: '/admin/ticket/reply',
    method: 'post',
    data
  })
}

export function closeTicket(id) {
  return request({
    url: `/admin/ticket/${id}/close`,
    method: 'post'
  })
}

export function getCoupons(params) {
  return request({
    url: '/admin/coupon',
    method: 'get',
    params
  })
}

export function createCoupon(data) {
  return request({
    url: '/admin/coupon',
    method: 'post',
    data
  })
}

export function deleteCoupon(id) {
  return request({
    url: `/admin/coupon/${id}`,
    method: 'delete'
  })
}

export function getKnowledgeList(params) {
  return request({
    url: '/admin/knowledge',
    method: 'get',
    params
  })
}

export function createKnowledge(data) {
  return request({
    url: '/admin/knowledge',
    method: 'post',
    data
  })
}

export function updateKnowledge(id, data) {
  return request({
    url: `/admin/knowledge/${id}`,
    method: 'put',
    data
  })
}

export function deleteKnowledge(id) {
  return request({
    url: `/admin/knowledge/${id}`,
    method: 'delete'
  })
}

export function getPaymentGateways() {
  return request({
    url: '/admin/payment/gateways',
    method: 'get'
  })
}

export function createPaymentGateway(data) {
  return request({
    url: '/admin/payment/gateways',
    method: 'post',
    data
  })
}

export function updatePaymentGateway(id, data) {
  return request({
    url: `/admin/payment/gateways/${id}`,
    method: 'put',
    data
  })
}

export function deletePaymentGateway(id) {
  return request({
    url: `/admin/payment/gateways/${id}`,
    method: 'delete'
  })
}

export function togglePaymentGateway(id, enabled) {
  return request({
    url: `/admin/payment/gateways/${id}/toggle`,
    method: 'post',
    data: { enabled }
  })
}

export function getPaymentStats(params) {
  return request({
    url: '/admin/payment/stats',
    method: 'get',
    params
  })
}

export function getPaymentRecords(params) {
  return request({
    url: '/admin/payment/records',
    method: 'get',
    params
  })
}

export function getTelegramBot() {
  return request({
    url: '/admin/telegram/bot',
    method: 'get'
  })
}

export function updateTelegramBot(data) {
  return request({
    url: '/admin/telegram/bot',
    method: 'put',
    data
  })
}

export function setTelegramWebhook(url) {
  return request({
    url: '/admin/telegram/webhook',
    method: 'post',
    data: { url }
  })
}

export function deleteTelegramWebhook() {
  return request({
    url: '/admin/telegram/webhook',
    method: 'delete'
  })
}

export function sendTelegramNotification(data) {
  return request({
    url: '/admin/telegram/notify',
    method: 'post',
    data
  })
}

export function broadcastTelegram(message) {
  return request({
    url: '/admin/telegram/broadcast',
    method: 'post',
    data: { message }
  })
}

export function getTelegramUsers(params) {
  return request({
    url: '/admin/telegram/users',
    method: 'get',
    params
  })
}

export function updateTelegramUserNotify(id, data) {
  return request({
    url: `/admin/telegram/users/${id}/notify`,
    method: 'put',
    data
  })
}

export function getMFAConfig() {
  return request({
    url: '/admin/mfa/config',
    method: 'get'
  })
}

export function updateMFAConfig(data) {
  return request({
    url: '/admin/mfa/config',
    method: 'put',
    data
  })
}

export function getNotificationTemplates(params) {
  return request({
    url: '/admin/notification/templates',
    method: 'get',
    params
  })
}

export function createNotificationTemplate(data) {
  return request({
    url: '/admin/notification/templates',
    method: 'post',
    data
  })
}

export function updateNotificationTemplate(id, data) {
  return request({
    url: `/admin/notification/templates/${id}`,
    method: 'put',
    data
  })
}

export function deleteNotificationTemplate(id) {
  return request({
    url: `/admin/notification/templates/${id}`,
    method: 'delete'
  })
}

export function getNotificationLogs(params) {
  return request({
    url: '/admin/notification/logs',
    method: 'get',
    params
  })
}

export function sendTestNotification(data) {
  return request({
    url: '/admin/notification/test',
    method: 'post',
    data
  })
}

export function getEmailConfig() {
  return request({
    url: '/admin/notification/email/config',
    method: 'get'
  })
}

export function updateEmailConfig(data) {
  return request({
    url: '/admin/notification/email/config',
    method: 'put',
    data
  })
}

export function getInviteConfig() {
  return request({
    url: '/admin/invite/config',
    method: 'get'
  })
}

export function updateInviteConfig(data) {
  return request({
    url: '/admin/invite/config',
    method: 'put',
    data
  })
}

export function getInviteStats() {
  return request({
    url: '/admin/invite/stats',
    method: 'get'
  })
}

export function getWithdrawals(params) {
  return request({
    url: '/admin/invite/withdrawals',
    method: 'get',
    params
  })
}

export function processWithdrawal(id, data) {
  return request({
    url: `/admin/invite/withdrawals/${id}/process`,
    method: 'post',
    data
  })
}

// Invite codes (registration control, every edition).
export function getInviteCodes(params) {
  return request({
    url: '/admin/invite/codes',
    method: 'get',
    params
  })
}

export function generateInviteCodes(data) {
  return request({
    url: '/admin/invite/codes',
    method: 'post',
    data
  })
}

export function revokeInviteCode(id) {
  return request({
    url: `/admin/invite/codes/${id}`,
    method: 'delete'
  })
}

export function getSystemConfigs(params) {
  return request({
    url: '/admin/system/configs',
    method: 'get',
    params
  })
}

export function getSystemConfig(key) {
  return request({
    url: `/admin/system/configs/${key}`,
    method: 'get'
  })
}

export function getSubscriptionSettings() {
  return request({
    url: '/admin/system/subscription-settings',
    method: 'get'
  })
}

export function setSystemConfig(key, data) {
  return request({
    url: `/admin/system/configs/${key}`,
    method: 'put',
    data
  })
}

export function deleteSystemConfig(key) {
  return request({
    url: `/admin/system/configs/${key}`,
    method: 'delete'
  })
}

export function getSystemAuditLogs(params) {
  return request({
    url: '/admin/system/audit-logs',
    method: 'get',
    params
  })
}

// ---------------------------------------------------------------------------
// Kernel-owned admin routes, /api/v4/admin (docs/guide/api-reference.md):
// administrators only, answers {data: ...}, refusals {error: {code, message}}.
// ---------------------------------------------------------------------------

const ADMIN_V4_BASE_URL = '/api/v4'
// A bulk request has 25 s on the server, over the 5 s default of the client.
const BULK_TIMEOUT_MS = 30_000
const ACTIVITY_TIMEOUT_MS = 15_000

function adminV4(config) {
  return request({ ...config, baseURL: ADMIN_V4_BASE_URL })
}

function dataOf(body) {
  return body && typeof body === 'object' && 'data' in body ? body.data : body
}

function positiveIds(ids) {
  return [...new Set((Array.isArray(ids) ? ids : []).map(Number).filter(id => Number.isInteger(id) && id > 0))]
}

// Last online of the users of one page, GET /api/v4/admin/users/activity
// (at most 200 ids). Answers [{ user_id, last_online_at }] in the order
// asked; last_online_at is Unix seconds, null for a user never seen. No ids
// is no request (the route refuses an empty list).
export async function getUsersActivity(ids, { signal } = {}) {
  const list = positiveIds(ids)
  if (!list.length) return []
  const body = await adminV4({
    url: '/admin/users/activity',
    method: 'get',
    params: { ids: list.join(',') },
    timeout: ACTIVITY_TIMEOUT_MS,
    signal
  })
  const users = dataOf(body)?.users
  return Array.isArray(users) ? users : []
}

// POST /api/v4/admin/users/bulk: ban, unban or reset_traffic for up to 200
// users, one request instead of one per row. Always answers per item
// ({ action, requested, succeeded, failed, results: [{ id, ok } | { id, ok:
// false, error: { code, message } }] }); only an invalid request is refused.
// reset_traffic applies once per idempotencyKey and user.
export async function bulkUsers(action, ids, { idempotencyKey } = {}) {
  const config = { url: '/admin/users/bulk', method: 'post', data: { action, ids: positiveIds(ids) }, timeout: BULK_TIMEOUT_MS }
  if (idempotencyKey) config.headers = { 'Idempotency-Key': idempotencyKey }
  return dataOf(await adminV4(config))
}

// POST /api/v4/admin/invite-codes/bulk: revoke up to 200 invite codes.
export async function bulkInviteCodes(action, ids) {
  return dataOf(await adminV4({ url: '/admin/invite-codes/bulk', method: 'post', data: { action, ids: positiveIds(ids) }, timeout: BULK_TIMEOUT_MS }))
}

// A page of the users granted a subscription group directly,
// GET /api/v4/admin/subscription-groups/:id/members. Answers
// { total, page, page_size, members: [{ user_id, email, banned, plan_id,
// expire_at, transfer_enable, next_renew_price, created_at, active }] };
// no credential. q is a substring of the e-mail, status active or expired.
export async function getSubscriptionGroupMembers(groupId, { page = 1, pageSize = 20, q = '', status = '' } = {}) {
  const params = { page, page_size: pageSize }
  if (q) params.q = q
  if (status) params.status = status
  return dataOf(await adminV4({
    url: `/admin/subscription-groups/${encodeURIComponent(groupId)}/members`,
    method: 'get',
    params
  }))
}

// A subscription group's node protocols as subscribers see them,
// GET /api/v4/admin/subscription-groups/:id/protocol-layout. Answers
// { group_id, protocols: [{ protocol_id, display_name }] } with every linked
// protocol in the group's order; display_name '' is the default
// "<node> - <protocol>".
export async function getGroupProtocolLayout(groupId) {
  return dataOf(await adminV4({ url: `/admin/subscription-groups/${encodeURIComponent(groupId)}/protocol-layout`, method: 'get' }))
}

// PUT the same path: protocols [{ protocol_id, display_name }] become the
// group's order and display names (each a linked protocol, once). Answers
// the layout afterwards.
export async function saveGroupProtocolLayout(groupId, protocols) {
  return dataOf(await adminV4({
    url: `/admin/subscription-groups/${encodeURIComponent(groupId)}/protocol-layout`,
    method: 'put',
    data: { protocols: protocols.map(item => ({ protocol_id: Number(item.protocol_id), display_name: String(item.display_name || '') })) }
  }))
}

// GET /api/v4/admin/subscription-groups/:id/protocols/:protocolId/nodes:
// the nodes the protocol produces in the group (one per entry), each
// { key, name, overrides, defaults } where defaults are the source's values.
export async function getGroupProtocolNodes(groupId, protocolId) {
  return dataOf(await adminV4({ url: `/admin/subscription-groups/${encodeURIComponent(groupId)}/protocols/${encodeURIComponent(protocolId)}/nodes`, method: 'get' }))
}

// PUT the same path: nodes { [key]: { field: value } } are the group's edits;
// a key left out or empty is reset to the source. order lists the node keys
// in the order the subscription shows them. Answers the nodes afterwards.
export async function saveGroupProtocolNodes(groupId, protocolId, nodes, order = []) {
  return dataOf(await adminV4({
    url: `/admin/subscription-groups/${encodeURIComponent(groupId)}/protocols/${encodeURIComponent(protocolId)}/nodes`,
    method: 'put',
    data: { nodes, order }
  }))
}

// DELETE /api/v4/admin/subscription-groups/:id/node-overrides: resets every
// edit the group made to its nodes.
export async function resetGroupNodeOverrides(groupId) {
  return dataOf(await adminV4({ url: `/admin/subscription-groups/${encodeURIComponent(groupId)}/node-overrides`, method: 'delete' }))
}

// POST /api/v4/kernel/notifications/telegram/test: sends one fixed test
// message through the configured bot and answers what Telegram said:
// { class, ok, message, target, error_code?, reason? }, class one of ok,
// invalid_token, chat_not_found, bot_blocked, rate_limited, not_configured,
// network_error (+ reason), unknown. No chat_id (the default) is the caller's
// own bound chat. Refusals are thrown: 409 telegram_not_bound, 403
// chat_not_allowed, 429 rate_limited with Retry-After. The answer holds no
// token, and `sensitive` keeps the failed request out of the console log.
export async function testTelegramBot(chatId) {
  const data = chatId ? { chat_id: chatId } : {}
  return dataOf(await adminV4({ url: '/kernel/notifications/telegram/test', method: 'post', data, sensitive: true }))
}

// POST /api/v4/admin/telegram/bindings: links a user (user_id or email) to
// a Telegram user ID by hand. Refusals are thrown (404 user_not_found, 409
// user_already_bound / telegram_already_bound).
export async function bindTelegramUser({ userId, email, telegramId }) {
  const data = { telegram_id: String(telegramId).trim() }
  if (userId) data.user_id = Number(userId)
  else data.email = String(email || '').trim()
  return dataOf(await adminV4({ url: '/admin/telegram/bindings', method: 'post', data }))
}

// DELETE /api/v4/admin/telegram/bindings/:user_id: unlinks a user's Telegram.
export async function unbindTelegramUser(userId) {
  return dataOf(await adminV4({ url: `/admin/telegram/bindings/${encodeURIComponent(userId)}`, method: 'delete' }))
}

// GET /api/v4/kernel/alerts: the kernel's alerts (certificates that were not
// renewed, CAs close to their end, phased processes that stalled). Answers
// { alerts: [...], summary: { active, critical, warning } }; the summary
// counts every active alert whatever the filters. status is active (default),
// resolved or all.
export async function getKernelAlerts({ status = 'active', kind = '', severity = '', limit = 0, signal } = {}) {
  const params = { status }
  if (kind) params.kind = kind
  if (severity) params.severity = severity
  if (limit) params.limit = limit
  const data = dataOf(await adminV4({ url: '/kernel/alerts', method: 'get', params, signal }))
  return {
    alerts: Array.isArray(data?.alerts) ? data.alerts : [],
    summary: { active: 0, critical: 0, warning: 0, ...(data?.summary || {}) }
  }
}

export default {
  getDashboard,
  createUser,
  getUserList,
  getUsersActivity,
  bulkUsers,
  getUserStats,
  updateUser,
  banUser,
  unbanUser,
  resetUserTraffic,
  getOrderList,
  getOrderStats,
  markOrderPaid,
  cancelOrder,
  getNodes,
  getNode,
  getNodeStats,
  getNodeLogs,
  getNodeHosting,
  updateNode,
  deleteNode,
  syncNodeProtocol,
  getNodeProtocols,
  createNodeProtocol,
  updateNodeProtocol,
  deleteNodeProtocol,
  getProtocolTemplates,
  getSubscriptionGroups,
  createSubscriptionGroup,
  updateSubscriptionGroup,
  deleteSubscriptionGroup,
  getSubscriptionGroupMembers,
  getGroupProtocolLayout,
  saveGroupProtocolLayout,
  getGroupProtocolNodes,
  saveGroupProtocolNodes,
  resetGroupNodeOverrides,
  testTelegramBot,
  getKernelAlerts,
  getSubscriptionTemplates,
  getSubscriptionProtocols,
  updateGroupProtocols,
  getAvailableProtocols,
  createSubscriptionTemplate,
  updateSubscriptionTemplate,
  deleteSubscriptionTemplate,
  previewSubscription,
  getPlans,
  createPlan,
  updatePlan,
  deletePlan,
  assignPlanToUser,
  getPlanGroups,
  addGroupToPlan,
  removeGroupFromPlan,
  getTickets,
  replyTicket,
  closeTicket,
  getCoupons,
  createCoupon,
  deleteCoupon,
  getKnowledgeList,
  createKnowledge,
  updateKnowledge,
  deleteKnowledge,
  getPaymentGateways,
  createPaymentGateway,
  updatePaymentGateway,
  deletePaymentGateway,
  togglePaymentGateway,
  getPaymentStats,
  getPaymentRecords,
  getTelegramBot,
  updateTelegramBot,
  setTelegramWebhook,
  deleteTelegramWebhook,
  sendTelegramNotification,
  broadcastTelegram,
  getTelegramUsers,
  updateTelegramUserNotify,
  getMFAConfig,
  updateMFAConfig,
  getNotificationTemplates,
  createNotificationTemplate,
  updateNotificationTemplate,
  deleteNotificationTemplate,
  getNotificationLogs,
  sendTestNotification,
  getEmailConfig,
  updateEmailConfig,
  getInviteConfig,
  updateInviteConfig,
  getInviteStats,
  getWithdrawals,
  processWithdrawal,
  getInviteCodes,
  generateInviteCodes,
  revokeInviteCode,
  bulkInviteCodes,
  getSystemConfigs,
  getSystemConfig,
  getSubscriptionSettings,
  setSystemConfig,
  deleteSystemConfig,
  getSystemAuditLogs
}

// Each user's traffic by destination and category, GET
// /api/v4/admin/traffic/destinations (docs/reference/destination-stats.md):
// the last `hours`, for one user and node or all (0), over one transport
// ('tcp' or 'udp') or all (''). Answers { totals, categories, domains,
// domain_count, transport, transports, settings }.
export async function getTrafficDestinations({ hours = 24, userId = 0, nodeId = 0, transport = '', limit = 100 } = {}) {
  const params = { hours, limit }
  if (transport) params.transport = transport
  if (userId) params.user_id = userId
  if (nodeId) params.node_id = nodeId
  return dataOf(await adminV4({ url: '/admin/traffic/destinations', method: 'get', params }))
}

// The statistics' settings: { enabled, retention_days }.
export async function getDestinationSettings() {
  return dataOf(await adminV4({ url: '/admin/traffic/destinations/settings', method: 'get' }))
}

export async function updateDestinationSettings(settings) {
  return dataOf(await adminV4({ url: '/admin/traffic/destinations/settings', method: 'put', data: settings }))
}

// The traffic category rules (GET /api/v4/admin/traffic/categories):
// { categories, builtin, rules, sources }. Rules are { kind (domain,
// network, protocol), value, category, note }; sources are { name, url,
// category, enabled, refresh_hours, entry_count, fetched_at, fetch_error }.
export async function getTrafficCategories() {
  return dataOf(await adminV4({ url: '/admin/traffic/categories', method: 'get' }))
}

export async function classifyTrafficDestination(domain, protocol = '') {
  return dataOf(await adminV4({ url: '/admin/traffic/categories/classify', method: 'get', params: { domain, protocol } }))
}

export async function createTrafficCategoryRule(rule) {
  return dataOf(await adminV4({ url: '/admin/traffic/categories/rules', method: 'post', data: rule }))
}

export async function updateTrafficCategoryRule(id, rule) {
  return dataOf(await adminV4({ url: `/admin/traffic/categories/rules/${id}`, method: 'put', data: rule }))
}

export async function deleteTrafficCategoryRule(id) {
  return dataOf(await adminV4({ url: `/admin/traffic/categories/rules/${id}`, method: 'delete' }))
}

export async function createTrafficCategorySource(source) {
  return dataOf(await adminV4({ url: '/admin/traffic/categories/sources', method: 'post', data: source }))
}

export async function updateTrafficCategorySource(id, source) {
  return dataOf(await adminV4({ url: `/admin/traffic/categories/sources/${id}`, method: 'put', data: source }))
}

export async function deleteTrafficCategorySource(id) {
  return dataOf(await adminV4({ url: `/admin/traffic/categories/sources/${id}`, method: 'delete' }))
}

export async function refreshTrafficCategorySource(id) {
  return dataOf(await adminV4({ url: `/admin/traffic/categories/sources/${id}/refresh`, method: 'post' }))
}

// The traffic priorities and per-user class caps the proxy nodes get
// (GET and PUT /api/v4/admin/traffic/qos): { enabled, priorities
// ({ category: 'high' | 'low' }), min_share_percent, default_egress_mbps,
// node_egress_mbps ({ node id: Mbit/s }), caps ([{ name, priority,
// limit_mbps, domains }]) }.
export async function getTrafficQos() {
  return dataOf(await adminV4({ url: '/admin/traffic/qos', method: 'get' }))
}

export async function updateTrafficQos(settings) {
  return dataOf(await adminV4({ url: '/admin/traffic/qos', method: 'put', data: settings }))
}
