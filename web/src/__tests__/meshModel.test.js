import { describe, expect, it } from 'vitest'
import { alertLabel, boundaryCount, deviceStatus, enrollmentState, hostGroupAdvertiser, inSharedAddressSpace, isFeatureDisabled, isKeptLocalNetwork, isWindowsMember, isLegacyLocalId, localLegacy, memberRows, parseLegacyMemberLines, portConflictDetail, securityBadges, STATUS_STALE_MS, statusSummary, unmanagedDetail } from '@/components/forward/meshModel'
import zhMesh from '@/locales/modules/zh-CN/mesh'
import enMesh from '@/locales/modules/en/mesh'

function keys(messages, prefix = '') {
  return Object.entries(messages).flatMap(([key, value]) =>
    value && typeof value === 'object' ? keys(value, `${prefix}${key}.`) : [`${prefix}${key}`])
}

const cn = { id: 1, name: '中国大陆', members: [
  { id: 11, node_ref: 'proxy-1', address: '10.150.0.1', home: true, boundary: true },
  { id: 12, node_ref: 'proxy-2', address: '10.150.0.2', home: false },
  { id: 13, node_ref: 'proxy-3', address: '10.150.0.3', home: true, boundary: false }
] }
const eu = { id: 2, name: '欧洲', members: [
  { id: 21, node_ref: 'proxy-1', address: '10.152.0.1', home: false },
  { id: 22, node_ref: 'proxy-2', address: '10.152.0.2', home: true, boundary: true }
] }

describe('mesh model', () => {
  it('answers one row per node with its other addresses', () => {
    const rows = memberRows([cn, eu])
    expect(rows.map(row => [row.id, row.region.id, row.others.map(other => other.address)])).toEqual([
      [11, 1, ['10.152.0.1']], [22, 2, ['10.150.0.2']], [13, 1, []]
    ])
    expect(boundaryCount(cn)).toBe(2)
    expect(boundaryCount(eu)).toBe(2)
  })

  it('gathers the key warnings of all of a node\'s memberships', () => {
    const rows = memberRows([
      { id: 1, members: [{ id: 1, node_ref: 'proxy-1', home: true, boundary: true, warnings: [] }] },
      { id: 2, members: [{ id: 2, node_ref: 'proxy-1', home: false, warnings: ['static_key_taken'] }] }
    ])
    expect(rows[0].keyWarnings).toEqual(['static_key_taken'])
    expect(enMesh.mesh.page.alerts.static_key_taken).toBeTruthy()
    expect(zhMesh.mesh.page.alerts.static_key_taken).toBeTruthy()
  })

  it('keeps the observed unmanaged peer warning when the home region is read last', () => {
    const rows = memberRows([
      { id: 2, members: [{ id: 2, node_ref: 'proxy-1', home: false, warnings: ['address_unmanaged'], unmanaged_peer_addresses: ['10.152.0.9'] }] },
      { id: 1, members: [{ id: 1, node_ref: 'proxy-1', home: true, boundary: true, warnings: ['address_unmanaged'], unmanaged_peer_addresses: ['10.152.0.9', '10.150.0.9'] }] }
    ])
    expect(rows[0].keyWarnings).toEqual(['address_unmanaged'])
    expect([...rows[0].unmanagedPeerAddresses]).toEqual(['10.152.0.9', '10.150.0.9'])
  })

  it('summarizes the last status', () => {
    const now = Date.parse('2026-11-25T08:00:00Z')
    const fresh = new Date(now - 30_000).toISOString()
    expect(statusSummary({}, now)).toEqual({ state: 'none', alerts: [] })
    expect(statusSummary({ status: { networks: [{ running: true }] }, status_received_at: fresh }, now).state).toBe('running')
    expect(statusSummary({
      status: { networks: [{ running: true }, { running: false, alerts: [{ code: 'address_conflict' }, { code: 'address_conflict' }] }] },
      status_received_at: fresh
    }, now)).toEqual({ state: 'stopped', alerts: [{ code: 'address_conflict', detail: '' }] })
    // A network's failure shows with its alerts, such as a refused peer.
    expect(statusSummary({
      status: { networks: [{ running: true, failure: { code: 'peer_not_native', detail: 'n-1' }, alerts: [{ code: 'peer_not_native' }] }] },
      status_received_at: fresh
    }, now)).toEqual({ state: 'running', alerts: [{ code: 'peer_not_native', detail: '' }] })
    // A network held until the admission list names its key is pending,
    // not stopped.
    expect(statusSummary({
      status: { networks: [{ running: true }, { running: false, failure: { code: 'native_keys_pending', detail: 'empty' } }] },
      status_received_at: fresh
    }, now)).toEqual({ state: 'pending', alerts: [{ code: 'native_keys_pending', detail: '' }] })
    expect(statusSummary({
      status: { networks: [{ running: false, failure: { code: 'native_keys_pending' } }, { running: false }] },
      status_received_at: fresh
    }, now).state).toBe('stopped')
    expect(enMesh.mesh.page.status.pending).toBeTruthy()
    expect(enMesh.mesh.page.alerts.native_keys_pending).toBeTruthy()
    for (const code of ['native_keys_unsupported', 'invalid_kind']) {
      expect(enMesh.mesh.page.alerts[code]).toBeTruthy()
      expect(zhMesh.mesh.page.alerts[code]).toBeTruthy()
    }
    expect(enMesh.mesh.page.alerts.peer_not_native).toBeTruthy()
    expect(zhMesh.mesh.page.alerts.peer_not_native).toBeTruthy()
    expect(statusSummary({ status: { networks: [] }, status_received_at: new Date(now - STATUS_STALE_MS - 1).toISOString() }, now).state).toBe('lost')
  })

  it('marks an enrolled device that has gone silent as lost', () => {
    const now = Date.parse('2026-11-25T08:00:00Z')
    expect(deviceStatus({ enrolled: true, last_seen_at: '2026-11-25T07:59:00Z' }, now).state).toBe('none')
    expect(deviceStatus({ enrolled: true, last_seen_at: '2026-11-25T07:50:00Z' }, now).state).toBe('lost')
    expect(deviceStatus({ enrolled: true }, now).state).toBe('lost')
    expect(deviceStatus({ status: { networks: [{ running: true }] }, status_received_at: '2026-11-25T07:59:30Z' }, now).state).toBe('running')
  })

  it('marks the running networks without forward secrecy', () => {
    expect(securityBadges({})).toEqual([])
    expect(securityBadges({ status: { networks: [{ id: 'cn', running: true, forward_secrecy: false }] } })).toEqual(['no_forward_secrecy'])
    expect(securityBadges({ status: { networks: [{ running: true, forward_secrecy: true }] } })).toEqual([])
    // A stopped network always reports false.
    expect(securityBadges({ status: { networks: [{ running: false, forward_secrecy: false }] } })).toEqual([])
    // A missing or non-boolean field is unknown.
    expect(securityBadges({ status: { networks: [{ running: true }, { running: true, forward_secrecy: 'no' }] } })).toEqual([])
    expect(securityBadges({ status: { networks: [{ running: true, forward_secrecy: true }, { running: true, forward_secrecy: false }] } })).toEqual(['no_forward_secrecy'])
  })

  it('reads the batch of a legacy delivery set, one node and address per line', () => {
    expect(parseLegacyMemberLines('proxy-3 10.126.0.20\n\n  proxy-4,\t10.126.0.21  \n')).toEqual([
      { node_ref: 'proxy-3', address: '10.126.0.20' }, { node_ref: 'proxy-4', address: '10.126.0.21' }
    ])
    expect(parseLegacyMemberLines('')).toEqual([])
    expect(parseLegacyMemberLines('proxy-3')).toBeNull()
    expect(parseLegacyMemberLines('proxy-3 10.126.0.20 extra')).toBeNull()
  })

  it('recognizes the local legacy network ids', () => {
    expect(['legacy-local', 'legacy-local-2', 'legacy-local-13'].every(isLegacyLocalId)).toBe(true)
    expect(['legacy-local-', 'legacy-local-x', 'legacy-local2', 'cn', '', undefined, null].some(isLegacyLocalId)).toBe(false)
  })

  it('keeps the local legacy networks out of the member state and alerts', () => {
    const unmanaged = [{ code: 'legacy_network_unmanaged' }]
    const member = {
      status: { networks: [
        { id: 'cn', running: true, forward_secrecy: true },
        { id: 'legacy-local', running: false, forward_secrecy: false, alerts: unmanaged },
        { id: 'legacy-local-2', running: true, forward_secrecy: false, alerts: unmanaged }
      ] },
      local_legacy: [{ id: 'legacy-local', running: false, address: '10.126.0.7/16', alerts: [] }]
    }
    expect(statusSummary(member, Date.now())).toEqual({ state: 'running', alerts: [] })
    expect(securityBadges(member)).toEqual([])
    expect(localLegacy(member)).toHaveLength(1)
    expect(localLegacy({})).toEqual([])
    // The same alert on a network the panel delivered is the member warning, not an alert badge.
    expect(statusSummary({ status: { networks: [{ id: 'cn', running: true, alerts: [{ code: 'legacy_network_unmanaged', detail: 'the local legacy configuration is invalid; the legacy network is not kept', reason: 'config_invalid' }] }] } }).alerts).toEqual([])
    expect(statusSummary({ status: { networks: [{ id: 'cn', running: true, alerts: [{ code: 'address_conflict' }] }] } }).alerts).toEqual([{ code: 'address_conflict', detail: '' }])
  })

  it('keeps the peer address of the refusal codes and labels it', () => {
    const net = alerts => ({ status: { networks: [{ id: 'cn', running: true, alerts }] } })
    expect(statusSummary(net([
      { code: 'unencrypted_refused', detail: '203.0.113.7' },
      { code: 'unencrypted_refused', detail: '203.0.113.7' },
      { code: 'unencrypted_refused', detail: '203.0.113.8' },
      { code: 'secret_mismatch', detail: '203.0.113.9' }
    ])).alerts).toEqual([
      { code: 'unencrypted_refused', detail: '203.0.113.7' },
      { code: 'unencrypted_refused', detail: '203.0.113.8' },
      { code: 'secret_mismatch', detail: '203.0.113.9' }
    ])
    // With no neighbours the code is the network's failure, and a no-detail alert of the same code is not repeated.
    expect(statusSummary({ status: { networks: [{ id: 'cn', running: false, failure: { code: 'handshake_refused', detail: '198.51.100.2' }, alerts: [{ code: 'handshake_refused' }] }] } }).alerts)
      .toEqual([{ code: 'handshake_refused', detail: '198.51.100.2' }])
    expect(statusSummary(net([{ code: 'security_mismatch' }])).alerts).toEqual([{ code: 'security_mismatch', detail: '' }])
    // The kernel's detail is address:port, [address]:port for IPv6.
    expect(statusSummary(net([{ code: 'unencrypted_refused', detail: '203.0.113.7:11010' }, { code: 'unencrypted_refused', detail: '[2001:db8::7]:11010' }])).alerts)
      .toEqual([{ code: 'unencrypted_refused', detail: '203.0.113.7:11010' }, { code: 'unencrypted_refused', detail: '[2001:db8::7]:11010' }])
    // Every other code is one badge, whatever detail each network gives it.
    expect(statusSummary({ status: { networks: [
      { id: 'cn', running: true, alerts: [{ code: 'peer_not_native', detail: 'n-1' }] },
      { id: 'eu', running: true, alerts: [{ code: 'peer_not_native', detail: 'n-2' }] },
      { id: 'us', running: false, failure: { code: 'native_keys_pending', detail: 'empty' }, alerts: [{ code: 'native_keys_pending', detail: 'self_missing' }] }
    ] } }).alerts).toEqual([{ code: 'peer_not_native', detail: '' }, { code: 'native_keys_pending', detail: '' }])
    for (const [lang, mod] of [['en', enMesh], ['zh', zhMesh]]) {
      const messages = mod.mesh.page.alerts
      const t = (key, params) => String(messages[key.replace('mesh.page.alerts.', '')]).replace('{peer}', params?.peer)
      const te = key => key.replace('mesh.page.alerts.', '') in messages
      for (const code of ['unencrypted_refused', 'handshake_refused', 'secret_mismatch', 'security_mismatch']) {
        expect(messages[code], `${lang} ${code}`).toBeTruthy()
        expect(messages[`${code}_peer`], `${lang} ${code}_peer`).toContain('{peer}')
        expect(alertLabel(t, te, { code, detail: '203.0.113.7' })).toContain('203.0.113.7')
        expect(alertLabel(t, te, { code, detail: '' })).toBe(messages[code])
      }
      expect(alertLabel(t, te, { code: 'brand_new_code', detail: 'x' })).toBe('brand_new_code')
    }
    expect(zhMesh.mesh.page.alerts.unencrypted_refused_peer).toBe('已丢弃 {peer} 的未加密流量')
    expect(zhMesh.mesh.page.alerts.handshake_refused_peer).toBe('与 {peer} 的握手未完成')
    expect(zhMesh.mesh.page.alerts.secret_mismatch_peer).toBe('与 {peer} 的网络名称或密钥不一致')
    expect(enMesh.mesh.page.alerts.handshake_refused_peer).toBe('Handshake with {peer} did not complete')
  })

  it('uses the ids the panel delivers: a kept network is outside them and has the legacy-local form', () => {
    expect(isKeptLocalNetwork({}, 'legacy-local')).toBe(true)
    expect(isKeptLocalNetwork({ delivered_ids: ['cn'] }, 'legacy-local-2')).toBe(true)
    expect(isKeptLocalNetwork({ delivered_ids: ['legacy-local'] }, 'legacy-local')).toBe(false)
    expect(isKeptLocalNetwork({ delivered_ids: [] }, 'mystery')).toBe(false)
    // A panel network with the legacy-local id counts in the state, and a kept one does not.
    const own = { delivered_ids: ['legacy-local'], status: { networks: [{ id: 'legacy-local', running: true, forward_secrecy: false }] } }
    expect(statusSummary(own, Date.now()).state).toBe('running')
    expect(securityBadges(own)).toEqual(['no_forward_secrecy'])
    const kept = { delivered_ids: [], status: { networks: [{ id: 'cn', running: true }, { id: 'legacy-local', running: false, alerts: [{ code: 'legacy_network_unmanaged' }] }] } }
    expect(statusSummary(kept, Date.now()).state).toBe('running')
    // The Agent's text of the alert on a delivered network is a hint; a kept entry's is not.
    expect(unmanagedDetail({ delivered_ids: ['old'], status: { networks: [{ id: 'old', alerts: [{ code: 'legacy_network_unmanaged', detail: 'a local legacy network has this name; the panel\'s network is not applied' }] }] } })).toBe("a local legacy network has this name; the panel's network is not applied")
    expect(unmanagedDetail({ delivered_ids: [], status: { networks: [{ id: 'legacy-local', alerts: [{ code: 'legacy_network_unmanaged', detail: 'kept' }] }] } })).toBe('')
    expect(unmanagedDetail({})).toBe('')
    // The port of a port conflict comes from its reason only.
    expect(portConflictDetail({ delivered_ids: ['cn'], status: { networks: [{ id: 'cn', alerts: [{ code: 'legacy_network_unmanaged', detail: '11010', reason: 'port_conflict' }] }] } })).toBe('11010')
    expect(portConflictDetail({ delivered_ids: ['cn'], status: { networks: [{ id: 'cn', alerts: [{ code: 'legacy_network_unmanaged', detail: '11010' }] }] } })).toBe('')
    expect(portConflictDetail({})).toBe('')
  })

  it('recognizes the disabled feature', () => {
    expect(isFeatureDisabled({ response: { status: 404, data: { error: { code: 'feature_disabled' } } } })).toBe(true)
    expect(isFeatureDisabled({ response: { status: 404, data: { error: { code: 'not_found' } } } })).toBe(false)
  })

  it('has the same message keys in both languages', () => {
    expect(keys(enMesh).sort()).toEqual(keys(zhMesh).sort())
  })

  it('answers the state of an enrollment credential', () => {
    const now = Date.parse('2026-11-25T08:00:00Z')
    expect(enrollmentState({ used_at: '2026-11-25T07:00:00Z', expires_at: '2026-11-25T07:30:00Z' }, now)).toBe('used')
    expect(enrollmentState({ expires_at: '2026-11-25T07:30:00Z' }, now)).toBe('expired')
    expect(enrollmentState({ expires_at: '2026-11-26T07:30:00Z' }, now)).toBe('valid')
  })
})

describe('inSharedAddressSpace', () => {
  it('marks a range that overlaps 100.64.0.0/10', () => {
    for (const cidr of ['100.64.0.0/10', '100.100.0.0/16', '100.127.255.0/24', ' 100.64.1.0/24 ', '100.0.0.0/8', '0.0.0.0/0']) {
      expect(inSharedAddressSpace(cidr), cidr).toBe(true)
    }
  })

  it('leaves other ranges and malformed input unmarked', () => {
    for (const cidr of ['10.150.0.0/16', '10.127.0.0/16', '100.63.255.0/24', '100.128.0.0/16', '100.64.0.0', '300.64.0.0/10', '100.64.0.0/33', '', null]) {
      expect(inSharedAddressSpace(cidr), String(cidr)).toBe(false)
    }
  })

  it('finds the node advertising a host group', () => {
    const now = Date.parse('2026-11-25T08:00:00Z')
    const fresh = new Date(now - 30_000).toISOString()
    const stale = new Date(now - STATUS_STALE_MS - 1000).toISOString()
    const node = (node_ref, hostGroups, received = fresh) => ({ node_ref, status_received_at: received, status: { networks: [{ running: true, hostGroups }] } })
    const cidr = '10.127.0.0/24'
    // An older kernel reports no hostGroups: nothing is claimed.
    expect(hostGroupAdvertiser([node('a', undefined)], cidr, now)).toBeNull()
    expect(hostGroupAdvertiser([{ node_ref: 'a' }], cidr, now)).toBeNull()
    expect(hostGroupAdvertiser([node('a', [{ cidr: '10.127.9.0/24', role: 'gateway', advertising: true }])], cidr, now)).toBeNull()
    expect(hostGroupAdvertiser([node('a', [{ cidr, role: 'gateway', advertising: true, withheld: false }]), node('b', [{ cidr, role: 'backup', advertising: false }])], cidr, now))
      .toEqual({ advertiser: 'a', role: 'gateway', withheld: false })
    expect(hostGroupAdvertiser([node('a', [{ cidr, role: 'gateway', advertising: false, withheld: true }]), node('b', [{ cidr, role: 'backup', advertising: true }])], cidr, now))
      .toEqual({ advertiser: 'b', role: 'backup', withheld: true })
    expect(hostGroupAdvertiser([node('a', [{ cidr, role: 'gateway', advertising: false, withheld: false }])], cidr, now))
      .toEqual({ advertiser: '', role: '', withheld: false })
    // A lost node's report is not used.
    expect(hostGroupAdvertiser([node('a', [{ cidr, role: 'gateway', advertising: true }], stale)], cidr, now)).toBeNull()
  })
})

describe('isWindowsMember', () => {
  it('is true only for a status that reports Windows', () => {
    expect(isWindowsMember({ status: { platform: 'windows' } })).toBe(true)
    expect(isWindowsMember({ status: { platform: ' Windows ' } })).toBe(true)
    expect(isWindowsMember({ status: { platform: 'linux' } })).toBe(false)
    expect(isWindowsMember({ status: { platform: 'darwin' } })).toBe(false)
    expect(isWindowsMember({ status: {} })).toBe(false)
    expect(isWindowsMember({})).toBe(false)
    expect(isWindowsMember(null)).toBe(false)
  })
})
