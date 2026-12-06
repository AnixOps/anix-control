import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { setLocale } from '@/i18n'
import { UiDataTable } from '@/ui'

// 组网 sections: the devices with their pool addresses, the intranet names
// with their duplicates, the region changes and the settings.

const api = vi.hoisted(() => ({
  listKernelMeshDevices: vi.fn(),
  createKernelMeshDevice: vi.fn(),
  getKernelMeshNames: vi.fn(),
  listKernelMeshChanges: vi.fn(),
  decideKernelMeshChange: vi.fn(),
  saveKernelMeshSettings: vi.fn(),
  listKernelMeshEnrollments: vi.fn(),
  createKernelMeshEnrollment: vi.fn(),
  revokeKernelMeshDevice: vi.fn(),
  listKernelMeshBridges: vi.fn(),
  listKernelMeshHostGroups: vi.fn(),
  listKernelMeshDeviceNames: vi.fn(),
  saveKernelMeshBridge: vi.fn(),
  listKernelMeshLegacyNetworks: vi.fn(),
  saveKernelMeshLegacyNetwork: vi.fn(),
  addKernelMeshLegacyBridge: vi.fn(),
  removeKernelMeshLegacyBridge: vi.fn(),
  listKernelMeshLegacyMembers: vi.fn(),
  addKernelMeshLegacyMembers: vi.fn(),
  migrateOutKernelMeshLegacyMembers: vi.fn(),
  cancelReplaceKernelMeshLegacyMembers: vi.fn(),
  getKernelMeshLegacyProgress: vi.fn(),
  getKernelMeshLegacyDecommission: vi.fn(),
  decommissionKernelMeshLegacyNetwork: vi.fn(),
  cancelKernelMeshLegacyDecommission: vi.fn(),
  dropKernelMeshLegacyDecommissionNodes: vi.fn(),
  listKernelMeshPaths: vi.fn(),
  saveKernelMeshPath: vi.fn(),
  deleteKernelMeshPath: vi.fn()
}))

vi.mock('@/api/kernel', async importOriginal => ({ ...(await importOriginal()), ...api }))

const MeshDevices = (await import('@/components/forward/mesh/MeshDevices.vue')).default
const MeshEnrollments = (await import('@/components/forward/mesh/MeshEnrollments.vue')).default
const MeshNames = (await import('@/components/forward/mesh/MeshNames.vue')).default
const MeshChanges = (await import('@/components/forward/mesh/MeshChanges.vue')).default
const MeshSettings = (await import('@/components/forward/mesh/MeshSettings.vue')).default
const MeshBridges = (await import('@/components/forward/mesh/MeshBridges.vue')).default
const MeshLegacy = (await import('@/components/forward/mesh/MeshLegacy.vue')).default
const MeshLegacyMembers = (await import('@/components/forward/mesh/MeshLegacyMembers.vue')).default
const MeshPaths = (await import('@/components/forward/mesh/MeshPaths.vue')).default
const MeshHostGroups = (await import('@/components/forward/mesh/MeshHostGroups.vue')).default
const { answerConfirms } = await import('./helpers/feedback')
const { nameSuffixProblem } = await import('@/components/forward/meshModel')

const REGIONS = [{ id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16' }, { id: 2, code: 'eu', name: '欧洲', cidr: '10.152.0.0/16' }]

describe('mesh addresses', () => {
  beforeEach(async () => {
    await setLocale('zh-CN')
    Object.values(api).forEach(fn => fn.mockReset())
  })

  it('lists the devices with their pool addresses and warnings', async () => {
    api.listKernelMeshDevices.mockResolvedValue([
      { id: 1, region_id: 1, hostname: 'phone', fqdn: 'phone.cn.mesh.internal', address: '10.150.128.0', address_used_at: '2026-11-25T08:00:00Z', warnings: [] },
      { id: 2, region_id: 1, hostname: 'old', fqdn: 'old.cn.mesh.internal', address: null, warnings: ['no_address'] }
    ])
    const wrapper = mount(MeshDevices, { props: { regions: REGIONS, pools: [{ region_id: 1, size: 32767, used: 1, low: false }] }, attachTo: document.body })
    await flushPromises()
    const text = wrapper.get('[data-testid="mesh-devices"]').text()
    expect(text).toContain('中国大陆 · 10.150.128.0')
    expect(text).toContain('phone.cn.mesh.internal')
    expect(text).toContain('地址已回收')
    expect(text).toContain('已用 1 / 32767')
    wrapper.unmount()
  })

  it('shows an enrolled device\'s reported status', async () => {
    api.listKernelMeshDevices.mockResolvedValue([
      { id: 3, region_id: 1, hostname: 'laptop', fqdn: 'laptop.cn.mesh.internal', address: '10.150.128.1', warnings: [], enrolled: true,
        status: { networks: [{ id: 'cn', running: true }] }, status_received_at: new Date().toISOString() }
    ])
    const wrapper = mount(MeshDevices, { props: { regions: REGIONS, pools: [] }, attachTo: document.body })
    await flushPromises()
    expect(wrapper.get('[data-testid="mesh-devices"]').text()).toContain('运行中')
    wrapper.unmount()
  })

  it('labels the refusal codes of a device with the peer address, and without it', async () => {
    api.listKernelMeshDevices.mockResolvedValue([
      { id: 3, region_id: 1, hostname: 'laptop', fqdn: 'laptop.cn.mesh.internal', address: '10.150.128.1', warnings: [], enrolled: true,
        status: { networks: [{ id: 'cn', running: true, alerts: [{ code: 'unencrypted_refused', detail: '203.0.113.7' }, { code: 'handshake_refused' }] }] }, status_received_at: new Date().toISOString() }
    ])
    const wrapper = mount(MeshDevices, { props: { regions: REGIONS, pools: [] }, attachTo: document.body })
    await flushPromises()
    const text = wrapper.get('[data-testid="mesh-devices"]').text()
    expect(text).toContain('已丢弃 203.0.113.7 的未加密流量')
    expect(text).toContain('握手未完成')
    expect(text).not.toContain('unencrypted_refused')
    wrapper.unmount()
  })

  it('marks a full node and the subnets it advertises', async () => {
    api.listKernelMeshDevices.mockResolvedValue([
      { id: 4, region_id: 1, hostname: 'router', fqdn: 'router.cn.mesh.internal', address: '10.150.0.9', warnings: [], role: 'full', subnets: ['192.168.1.0/24'],
        subnet_request: { subnets: ['192.168.2.0/24', '172.16.0.0/16'], requested_at: '2026-11-25T08:00:00Z' } }
    ])
    api.listKernelMeshEnrollments.mockResolvedValue([
      { id: 5, region_id: 1, hostname: 'router', role: 'full', address: '10.150.0.9', expires_at: '2026-11-26T08:00:00Z', used_at: null, device_id: null }
    ])
    const devices = mount(MeshDevices, { props: { regions: REGIONS, pools: [] }, attachTo: document.body })
    const enrollments = mount(MeshEnrollments, { props: { regions: REGIONS }, attachTo: document.body })
    await flushPromises()
    expect(devices.get('[data-testid="mesh-devices"]').text()).toContain('完整节点 · 通告 192.168.1.0/24')
    expect(devices.get('[data-testid="mesh-device-request"]').text()).toBe('申请通告 192.168.2.0/24, 172.16.0.0/16')
    expect(devices.get('[data-testid="mesh-devices"]').text()).toContain('网段申请待审批')
    expect(enrollments.get('[data-testid="mesh-enrollment-table"]').text()).toContain('完整节点 · 10.150.0.9')
    devices.unmount()
    enrollments.unmount()
  })

  it('lists the enrollment credentials and shows an issued token once', async () => {
    api.listKernelMeshEnrollments.mockResolvedValue([
      { id: 3, region_id: 0, hostname: 'laptop', expires_at: '2026-11-26T08:00:00Z', used_at: '2026-11-25T08:00:00Z', device_id: 5 }
    ])
    api.createKernelMeshEnrollment.mockResolvedValue({ id: 4, hostname: 'office', token: 'mse_ONETIME' })
    const wrapper = mount(MeshEnrollments, { props: { regions: REGIONS }, attachTo: document.body })
    await flushPromises()
    const text = wrapper.get('[data-testid="mesh-enrollment-table"]').text()
    expect(text).toContain('按延迟自动选择')
    expect(text).toContain('已使用')
    await wrapper.get('[data-testid="mesh-enrollment-add"]').trigger('click')
    await flushPromises()
    const input = document.querySelector('[data-testid="mesh-enrollment-hostname"] input') || document.querySelector('[data-testid="mesh-enrollment-form"] input')
    input.value = 'office'
    input.dispatchEvent(new Event('input'))
    document.querySelector('[data-testid="mesh-enrollment-save"]').click()
    await flushPromises()
    expect(api.createKernelMeshEnrollment).toHaveBeenCalledWith(expect.objectContaining({ hostname: 'office', regionId: '0', hours: 24 }))
    expect(document.querySelector('[data-testid="mesh-enrollment-issued"] input').value).toBe('mse_ONETIME')
    wrapper.unmount()
  })

  it('marks duplicate names and lists the unnamed nodes', async () => {
    api.getKernelMeshNames.mockResolvedValue({
      suffix: 'mesh.internal',
      entries: [
        { fqdn: 'db.cn.mesh.internal', address: '10.150.0.3', source: 'node', ref: 'proxy-1', duplicate: true },
        { fqdn: 'db.cn.mesh.internal', address: '10.127.0.9', source: 'host_group', ref: '4', duplicate: true },
        { fqdn: 'vm.cn.mesh.internal', address: '192.168.1.2', source: 'local', ref: '5', duplicate: false, bridged_by: [] },
        { fqdn: 'nas.cn.mesh.internal', address: '192.168.50.7', source: 'external', ref: '6', duplicate: false, bridged_by: [] },
        { fqdn: 'camera.cn.mesh.internal', address: '192.168.50.8', source: 'local', ref: '7', duplicate: false, bridged_by: ['proxy-2', 'proxy-8'] }
      ],
      unnamed: [{ node_ref: 'proxy-9', node_name: '香港 01' }]
    })
    const wrapper = mount(MeshNames, { props: { members: [{ node_ref: 'proxy-2', node_name: 'bridge-a' }] }, attachTo: document.body })
    await flushPromises()
    expect(wrapper.find('[data-testid="mesh-names-suffix-invalid"]').exists()).toBe(false)
    const text = wrapper.get('[data-testid="mesh-names"]').text()
    expect(text).toContain('重名')
    expect(text).toContain('局域网设备')
    expect(text).toContain('外部网络设备')
    expect(text).toContain('经 bridge-a、proxy-8 桥接')
    expect(text).toContain('名称.地区代码.mesh.internal')
    expect(wrapper.get('[data-testid="mesh-names-unnamed"]').text()).toContain('香港 01')
    wrapper.unmount()
  })

  it('lists the pending region changes', async () => {
    api.listKernelMeshChanges.mockResolvedValue([
      { id: 3, node_ref: 'proxy-1', from_region_id: 1, to_region_id: 2, source: 'member', status: 'pending', reason: 'relocated', old_address: '10.150.0.1', new_address: '', created_at: '2026-11-25T08:00:00Z' }
    ])
    const wrapper = mount(MeshChanges, { props: { regions: REGIONS, members: [{ node_ref: 'proxy-1', node_name: 'hk-01' }] }, attachTo: document.body })
    await flushPromises()
    expect(api.listKernelMeshChanges).toHaveBeenCalledWith('pending')
    const text = wrapper.get('[data-testid="mesh-changes"]').text()
    expect(text).toContain('hk-01')
    expect(text).toContain('中国大陆 → 欧洲')
    expect(text).toContain('成员申请')
    wrapper.unmount()
  })

  it('saves the settings with the reserved ranges', async () => {
    api.saveKernelMeshSettings.mockResolvedValue({})
    const wrapper = mount(MeshSettings, {
      props: { settings: { name_suffix: 'mesh.internal', host_group_supernet: '10.127.0.0/16', host_group_prefix: 24, reserved_ranges: ['10.126.0.0/16'] } },
      attachTo: document.body
    })
    await flushPromises()
    await wrapper.get('textarea').setValue('10.126.0.0/16\n192.168.50.0/24')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.saveKernelMeshSettings).toHaveBeenCalledTimes(1)
    const [input] = api.saveKernelMeshSettings.mock.calls[0]
    expect(input.nameSuffix).toBe('mesh.internal')
    expect(input.reservedRanges.filter(Boolean)).toEqual(['10.126.0.0/16', '192.168.50.0/24'])
    expect(wrapper.emitted().changed).toBeTruthy()
    wrapper.unmount()
  })

  describe('changing the transition or responder port', () => {
    const saved = { name_suffix: 'mesh.internal', host_group_supernet: '10.127.0.0/16', host_group_prefix: 24, reserved_ranges: [], responder_port: 11013, transition_port: 11012 }
    async function submitWith(field, value, answer) {
      api.saveKernelMeshSettings.mockResolvedValue({})
      const confirms = answerConfirms(answer)
      const wrapper = mount(MeshSettings, { props: { settings: saved }, attachTo: document.body })
      await flushPromises()
      if (field) {
        wrapper.vm.form[field] = value
        await wrapper.vm.$nextTick()
      }
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      return { wrapper, confirms }
    }

    it('saves without asking while the ports stay', async () => {
      const { wrapper, confirms } = await submitWith(null, null, true)
      expect(confirms.calls).toHaveLength(0)
      expect(api.saveKernelMeshSettings).toHaveBeenCalledTimes(1)
      wrapper.unmount()
    })

    it('asks a second time for a new transition port and saves only when confirmed', async () => {
      const declined = await submitWith('transitionPort', 12000, false)
      expect(declined.confirms.calls).toHaveLength(1)
      expect(declined.confirms.last().message).toContain('过渡端口')
      expect(api.saveKernelMeshSettings).not.toHaveBeenCalled()
      declined.wrapper.unmount()
      declined.confirms.stop()

      api.saveKernelMeshSettings.mockReset()
      const accepted = await submitWith('transitionPort', 12000, true)
      expect(accepted.confirms.calls).toHaveLength(1)
      expect(api.saveKernelMeshSettings).toHaveBeenCalledTimes(1)
      expect(api.saveKernelMeshSettings.mock.calls[0][0].transitionPort).toBe(12000)
      accepted.wrapper.unmount()
    })

    it('asks for a new responder port as well', async () => {
      const { wrapper, confirms } = await submitWith('responderPort', 12001, false)
      expect(confirms.calls).toHaveLength(1)
      expect(confirms.last().message).toContain('探测响应端口')
      expect(api.saveKernelMeshSettings).not.toHaveBeenCalled()
      wrapper.unmount()
    })
  })

  it('refuses a domain suffix outside internal before saving and flags a saved one', async () => {
    const wrapper = mount(MeshSettings, {
      props: { settings: { name_suffix: 'mesh.home.arpa', host_group_supernet: '10.127.0.0/16', host_group_prefix: 24, reserved_ranges: [], warnings: ['name_suffix_invalid'] } },
      attachTo: document.body
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="mesh-settings-suffix-invalid"]').exists()).toBe(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.saveKernelMeshSettings).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('后缀须位于 internal 之下且至少两级')
    wrapper.unmount()
  })

  it('marks the names as not delivered while the saved suffix breaks the rule', async () => {
    api.getKernelMeshNames.mockResolvedValue({
      suffix: 'mesh.home.arpa',
      suffix_invalid: true,
      entries: [{ fqdn: 'db.cn.mesh.home.arpa', address: '10.150.0.3', source: 'node', ref: 'proxy-1', duplicate: false }],
      unnamed: []
    })
    const wrapper = mount(MeshNames, { attachTo: document.body })
    await flushPromises()
    expect(wrapper.get('[data-testid="mesh-names-suffix-invalid"]').text()).toContain('暂未下发到节点')
    wrapper.unmount()
  })

  it('checks the domain suffix as the kernel does', () => {
    for (const good of ['mesh.internal', 'Mesh.Internal.', 'MESH.INTERNAL', ' lab.mesh.internal ', 'xn--fiqs8s.internal', `${'a'.repeat(63)}.internal`]) {
      expect(nameSuffixProblem(good), good).toBe('')
    }
    for (const bad of ['internal', 'local', 'com', 'home.arpa', 'mesh.home.arpa', 'mesh.local', 'corp.example', 'internal.mesh', 'xinternal', 'mesh.xinternal']) {
      expect(nameSuffixProblem(bad), bad).toBe('internal')
    }
    // Only ASCII letters are lowercased, as on the server: U+0130 and the
    // Kelvin sign stay as they are and are refused.
    for (const bad of ['', '.mesh.internal', 'mesh..internal', '-mesh.internal', 'mesh_lab.internal', `${'a'.repeat(64)}.internal`, 'MESH.\u0130NTERNAL', '\u212Aube.internal', '中国.internal']) {
      expect(nameSuffixProblem(bad), bad).toBe('labels')
    }
    expect(nameSuffixProblem(`${`${'a'.repeat(63)}.`.repeat(2)}${'a'.repeat(36)}.internal`)).toBe('length')
  })

  it('lists the external network bridges and saves one with its allowed sources', async () => {
    const members = [
      { node_ref: 'proxy-1', node_name: 'edge', address: '10.150.0.1', region: REGIONS[0] },
      { node_ref: 'proxy-2', node_name: 'home', address: '10.150.0.2', region: REGIONS[0] },
      { node_ref: 'proxy-3', node_name: 'paris', address: '10.152.0.1', region: REGIONS[1] }
    ]
    api.listKernelMeshBridges.mockResolvedValue([
      { id: 1, node_ref: 'proxy-1', node_name: 'edge', region_id: 1, interface: 'ext0', routes: ['100.100.1.2/32'],
        allow: [{ entry: 'device:4', kind: 'device', name: 'phone', prefixes: [] }], expanded: [], applied_digest: 'x', confirmed: false,
        held: ['10.150.128.4/32'], warnings: ['bridge_unconfirmed'] }
    ])
    api.listKernelMeshDevices.mockResolvedValue([{ id: 4, region_id: 1, hostname: 'phone', address: '10.150.128.4' }, { id: 5, region_id: 2, hostname: 'laptop', address: '10.152.128.0' }])
    api.listKernelMeshHostGroups.mockResolvedValue([{ id: 6, name: 'vms', segment: '10.127.0.0/24', region_id: 1 }])
    api.saveKernelMeshBridge.mockResolvedValue({ id: 2 })
    const wrapper = mount(MeshBridges, { props: { regions: REGIONS, members }, attachTo: document.body })
    await flushPromises()
    const text = wrapper.get('[data-testid="mesh-bridge-table"]').text()
    expect(text).toContain('100.100.1.2/32')
    expect(text).toContain('外部网络')
    expect(text).toContain('未确认')
    expect(text).toContain('待确认地址：10.150.128.4/32')

    await wrapper.get('[data-testid="mesh-bridge-add"]').trigger('click')
    await flushPromises()
    const allow = document.querySelector('[data-testid="mesh-bridge-allow"]')
    expect(allow.textContent).toContain('edge')
    expect(allow.textContent).toContain('phone')
    expect(allow.textContent).toContain('vms')
    expect(allow.textContent).not.toContain('laptop')
    expect(allow.textContent).not.toContain('paris')
    const form = document.querySelector('[data-testid="mesh-bridge-form"]')
    const iface = form.querySelector('input[placeholder="ext0"]')
    iface.value = 'eth1'
    iface.dispatchEvent(new Event('input'))
    const routes = form.querySelector('textarea')
    routes.value = '192.168.50.0/24'
    routes.dispatchEvent(new Event('input'))
    allow.querySelectorAll('[role="checkbox"]')[1].click()
    await flushPromises()
    document.querySelector('[data-testid="mesh-bridge-save"]').click()
    await flushPromises()
    expect(api.saveKernelMeshBridge).toHaveBeenCalledWith(null, { node: 'proxy-2', iface: 'eth1', routes: ['192.168.50.0/24'], allow: ['device:4'] })
    expect(wrapper.emitted().changed).toBeTruthy()
    wrapper.unmount()
  })

  const LEGACY_MEMBERS = [
    { node_ref: 'proxy-1', node_name: 'edge', address: '10.150.0.1', region: REGIONS[0] },
    { node_ref: 'proxy-2', node_name: 'home', address: '10.150.0.2', region: REGIONS[0] },
    { node_ref: 'proxy-3', node_name: 'far', address: '10.152.0.1', region: REGIONS[1] },
    { node_ref: 'proxy-4', node_name: 'extra', address: '10.150.0.3', region: REGIONS[0] }
  ]
  const legacyNetwork = (extra = {}) => ({
    id: 1, code: 'old', name: 'Old Net', secure_mode: false, cipher: 'aes-gcm', listen_port: 11011, cidr: '10.126.0.0/16', subnets: ['192.168.50.0/24'], peers: ['old.example.com:11010'],
    bridges: [], bridges_by_region: [], bridge_alerts: [], warnings: [], ...extra
  })

  it('lists the legacy networks with their bridges, alerts and warnings, and sends an empty key on an edit', async () => {
    api.listKernelMeshLegacyNetworks.mockResolvedValue([
      legacyNetwork({
        bridges: [{ id: 3, node_ref: 'proxy-1', node_name: 'edge', address: '10.126.0.5', region_id: 1, online: true }],
        bridges_by_region: [{ region_id: 1, region_code: 'cn', total: 1, online: 1 }, { region_id: 2, region_code: 'eu', total: 0, online: 0 }],
        bridge_alerts: [{ code: 'legacy_bridge_insufficient', region_id: 1, region_code: 'cn', online: 1, total: 1 }],
        warnings: ['bridge_address_conflict', 'legacy_bridge_platform_unsupported', 'legacy_bridge_platform_unknown']
      }),
      { id: 2, code: 'ok', name: 'Fine Net', secure_mode: true, cipher: 'chacha20', listen_port: 11022, cidr: '10.130.0.0/16', subnets: [], peers: [], bridges: [], bridges_by_region: [], bridge_alerts: [{ code: 'legacy_bridge_missing', region_id: null, region_code: '', online: 0, total: 0 }], warnings: [] }
    ])
    api.saveKernelMeshLegacyNetwork.mockResolvedValue({ id: 1 })
    const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
    await flushPromises()
    const text = wrapper.get('[data-testid="mesh-legacy-table"]').text()
    expect(text).toContain('Old Net')
    expect(text).toContain('默认模式（未启用前向保密）')
    expect(text).toContain('端口 11011')
    expect(text).toContain('10.126.0.0/16')
    expect(text).toContain('edge')
    expect(text).toContain('中国大陆：在线 1 / 1')
    expect(text).toContain('cn：在线桥接节点不足 2 台（在线 1 / 指定 1）')
    expect(text).toContain('桥接地址与其他节点冲突')
    expect(text).toContain('桥接节点须为 Linux')
    expect(text).toContain('桥接节点平台未知')
    expect(text).toContain('未指定桥接节点')

    const table = wrapper.findComponent(UiDataTable)
    await table.props('rowActions')(table.props('rows')[0]).find(item => item.key === 'edit').onSelect()
    await flushPromises()
    const form = document.querySelector('[data-testid="mesh-legacy-form"]')
    expect(form.querySelector('input[type="password"]').value).toBe('')
    expect(form.querySelector('[data-testid="mesh-legacy-port"]').value).toBe('11011')
    // The name is the existing network's and does not change.
    expect(form.querySelector('[data-testid="mesh-legacy-name"]').disabled).toBe(true)
    document.querySelector('[data-testid="mesh-legacy-save"]').click()
    await flushPromises()
    expect(api.saveKernelMeshLegacyNetwork).toHaveBeenCalledWith(1, {
      code: 'old', name: 'Old Net', secret: '', listen_port: 11011, secure_mode: false, cipher: 'aes-gcm', cidr: '10.126.0.0/16', subnets: ['192.168.50.0/24'], peers: ['old.example.com:11010']
    })
    expect(wrapper.emitted().changed).toBeTruthy()
    wrapper.unmount()
  })

  it('shows a missing bridge as severe and an insufficient one as a warning, with the counts', async () => {
    api.listKernelMeshLegacyNetworks.mockResolvedValue([
      legacyNetwork({
        bridge_alerts: [
          { code: 'legacy_bridge_missing', region_id: 1, region_code: 'cn', online: 0, total: 2 },
          { code: 'legacy_bridge_insufficient', region_id: 2, region_code: 'eu', online: 1, total: 2 }
        ]
      })
    ])
    const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
    await flushPromises()
    const badges = wrapper.findAll('[data-testid="mesh-legacy-alert"]')
    expect(badges).toHaveLength(2)
    expect(badges[0].text()).toBe('cn：无在线桥接节点（在线 0 / 指定 2）')
    expect(badges[0].classes().join(' ')).toMatch(/danger/)
    expect(badges[1].text()).toBe('eu：在线桥接节点不足 2 台（在线 1 / 指定 2）')
    expect(badges[1].classes().join(' ')).toMatch(/warning/)
    wrapper.unmount()
  })

  it('suggests the first unused port from 11011 that is not 11010, 11012 or 11013 for a new network and sends it', async () => {
    api.listKernelMeshLegacyNetworks.mockResolvedValue([legacyNetwork({ listen_port: 11011 }), legacyNetwork({ id: 2, code: 'two', name: 'Two', listen_port: 11012 })])
    api.saveKernelMeshLegacyNetwork.mockResolvedValue({ id: 3 })
    const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
    await flushPromises()
    wrapper.get('[data-testid="mesh-legacy-add"]').trigger('click')
    await flushPromises()
    const form = document.querySelector('[data-testid="mesh-legacy-form"]')
    expect(form.querySelector('[data-testid="mesh-legacy-port"]').value).toBe('11014')
    expect(form.querySelector('[data-testid="mesh-legacy-name"]').disabled).toBe(false)
    wrapper.unmount()
  })

  it('skips the saved responder and transition ports when it suggests a port', async () => {
    api.listKernelMeshLegacyNetworks.mockResolvedValue([])
    const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS, settings: { responder_port: 11011, transition_port: 11012 } }, attachTo: document.body })
    await flushPromises()
    wrapper.get('[data-testid="mesh-legacy-add"]').trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-testid="mesh-legacy-port"]').value).toBe('11013')
    wrapper.unmount()
  })

  it('suggests 11011 while no network exists and skips the used ports after it', async () => {
    api.listKernelMeshLegacyNetworks.mockResolvedValue([])
    const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
    await flushPromises()
    wrapper.get('[data-testid="mesh-legacy-add"]').trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-testid="mesh-legacy-port"]').value).toBe('11011')
    wrapper.unmount()
  })

  it('shows the refusal of a bridge node that does not run Linux', async () => {
    // The first bridge of region eu asks about redundancy; accepting it sends the request the server refuses.
    const confirms = answerConfirms(true)
    api.addKernelMeshLegacyBridge.mockRejectedValue({ response: { status: 400, data: { error: { code: 'invalid_request', message: 'legacy bridge nodes must run Linux (node reports windows)' } } } })
    api.listKernelMeshLegacyNetworks.mockResolvedValue([legacyNetwork({ bridges: [] })])
    const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
    await flushPromises()
    const table = wrapper.findComponent(UiDataTable)
    await table.props('rowActions')(table.props('rows')[0]).find(item => item.key === 'bridge').onSelect()
    await flushPromises()
    wrapper.vm.bridgeForm.node = 'proxy-3'
    wrapper.vm.bridgeForm.address = '10.126.0.9'
    document.querySelector('[data-testid="mesh-legacy-bridge-save"]').click()
    await flushPromises()
    expect(confirms.calls).toHaveLength(1)
    expect(document.body.textContent).toContain('legacy bridge nodes must run Linux (node reports windows)')
  })

  it('asks before the designated bridges of a region stay or drop below 2', async () => {
    const confirms = answerConfirms(false)
    api.addKernelMeshLegacyBridge.mockResolvedValue({ id: 9 })
    api.removeKernelMeshLegacyBridge.mockResolvedValue(null)
    api.listKernelMeshLegacyNetworks.mockResolvedValue([
      legacyNetwork({
        bridges: [
          { id: 3, node_ref: 'proxy-1', node_name: 'edge', address: '10.126.0.5', region_id: 1, online: true },
          { id: 4, node_ref: 'proxy-2', node_name: 'home', address: '10.126.0.6', region_id: 1, online: true }
        ]
      })
    ])
    const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
    await flushPromises()
    const table = wrapper.findComponent(UiDataTable)
    const action = key => table.props('rowActions')(table.props('rows')[0]).find(item => item.key === key)
    const addBridge = async (node, address) => {
      await action('bridge').onSelect()
      await flushPromises()
      wrapper.vm.bridgeForm.node = node
      wrapper.vm.bridgeForm.address = address
      document.querySelector('[data-testid="mesh-legacy-bridge-save"]').click()
      await flushPromises()
    }

    // The first designated bridge of region eu leaves 1 there: the page asks, and a refusal sends nothing.
    await addBridge('proxy-3', '10.126.0.9')
    expect(confirms.calls).toHaveLength(1)
    expect(confirms.last().title).toBe('桥接节点少于 2 台')
    expect(confirms.last().message).toContain('欧洲 地区指定的桥接节点为 1 台')
    expect(api.addKernelMeshLegacyBridge).not.toHaveBeenCalled()
    // Accepted, it is added.
    confirms.answer(true)
    document.querySelector('[data-testid="mesh-legacy-bridge-save"]').click()
    await flushPromises()
    expect(api.addKernelMeshLegacyBridge).toHaveBeenCalledWith(1, { node: 'proxy-3', address: '10.126.0.9' })

    // A third bridge in region cn leaves 3 there: no question.
    const asked = confirms.calls.length
    api.addKernelMeshLegacyBridge.mockClear()
    await addBridge('proxy-4', '10.126.0.10')
    expect(confirms.calls).toHaveLength(asked)
    expect(api.addKernelMeshLegacyBridge).toHaveBeenCalledWith(1, { node: 'proxy-4', address: '10.126.0.10' })
    wrapper.unmount()
  })

  it('warns in the removal question when it leaves fewer than 2 designated bridges', async () => {
    const confirms = answerConfirms(false)
    api.listKernelMeshLegacyNetworks.mockResolvedValue([
      legacyNetwork({
        bridges: [
          { id: 3, node_ref: 'proxy-1', node_name: 'edge', address: '10.126.0.5', region_id: 1, online: true },
          { id: 4, node_ref: 'proxy-2', node_name: 'home', address: '10.126.0.6', region_id: 1, online: true },
          { id: 5, node_ref: 'proxy-3', node_name: 'far', address: '10.126.0.7', region_id: 2, online: true }
        ]
      })
    ])
    const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
    await flushPromises()
    const table = wrapper.findComponent(UiDataTable)
    const actions = table.props('rowActions')(table.props('rows')[0])
    // Region cn keeps one of two after removing a bridge; region eu keeps none.
    await actions.find(item => item.key === 'remove-3').onSelect()
    expect(confirms.last().message).toContain('中国大陆 地区指定的桥接节点为 1 台')
    await actions.find(item => item.key === 'remove-5').onSelect()
    expect(confirms.last().message).toContain('欧洲 地区指定的桥接节点为 0 台')
    wrapper.unmount()
  })

  it('marks a host group whose instance ids other nodes report', async () => {
    const members = [
      { node_ref: 'proxy-1', node_name: 'edge', address: '10.150.0.1', region: REGIONS[0] },
      { node_ref: 'proxy-2', node_name: 'home', address: '10.150.0.2', region: REGIONS[0] }
    ]
    api.listKernelMeshHostGroups.mockResolvedValue([
      {
        id: 6, name: 'vms', segment: '100.127.0.0/24', gateway_ref: 'proxy-1', standby_ref: 'proxy-2', region_id: 1,
        warnings: ['shared_address_space', 'gateway_instance_shared', 'standby_instance_shared'],
        gateway_shared_with: ['proxy-2'], standby_shared_with: ['proxy-1']
      },
      { id: 7, name: 'lab', segment: '10.127.1.0/24', gateway_ref: 'proxy-2', region_id: 1, warnings: [], gateway_shared_with: [], standby_shared_with: [] }
    ])
    api.listKernelMeshDeviceNames.mockResolvedValue([])
    const wrapper = mount(MeshHostGroups, { props: { regions: REGIONS, members }, attachTo: document.body })
    await flushPromises()
    const rows = wrapper.get('[data-testid="mesh-host-group-table"]').findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('vms')
    expect(rows[0].text()).toContain('位于共享地址段')
    expect(rows[0].text()).toContain('网关实例 ID 与 home 重复')
    expect(rows[0].text()).toContain('备用网关实例 ID 与 edge 重复')
    expect(rows[1].text()).not.toContain('网关实例 ID')
    expect(rows[1].text()).not.toContain('备用网关实例 ID')
    expect(wrapper.find('[data-testid="mesh-host-group-instance-help"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('warns of a host group whose gateway runs Windows', async () => {
    const members = [
      { node_ref: 'proxy-1', node_name: 'edge', address: '10.150.0.1', region: REGIONS[0], status: { platform: 'windows' } },
      { node_ref: 'proxy-2', node_name: 'home', address: '10.150.0.2', region: REGIONS[0], status: { platform: 'linux' } }
    ]
    api.listKernelMeshHostGroups.mockResolvedValue([
      { id: 6, name: 'vms', segment: '10.127.0.0/24', gateway_ref: 'proxy-1', region_id: 1, warnings: ['gateway_windows'], gateway_shared_with: [], standby_shared_with: [] },
      { id: 7, name: 'lab', segment: '10.127.1.0/24', gateway_ref: 'proxy-2', region_id: 1, warnings: [], gateway_shared_with: [], standby_shared_with: [] }
    ])
    api.listKernelMeshDeviceNames.mockResolvedValue([])
    const wrapper = mount(MeshHostGroups, { props: { regions: REGIONS, members }, attachTo: document.body })
    await flushPromises()
    const rows = wrapper.get('[data-testid="mesh-host-group-table"]').findAll('tbody tr')
    expect(rows[0].text()).toContain('网关或备用网关为 Windows 节点，不通告该网段。请改选其他平台的节点。')
    expect(rows[1].text()).not.toContain('Windows')
    wrapper.unmount()
  })

  it('lists the custom paths with their state and warnings', async () => {
    const members = [
      { node_ref: 'proxy-1', node_name: 'edge', address: '10.150.0.1', region: REGIONS[0] },
      { node_ref: 'proxy-2', node_name: 'home', address: '10.150.0.2', region: REGIONS[0] },
      { node_ref: 'proxy-3', node_name: 'hop', address: '10.150.0.3', region: REGIONS[0] }
    ]
    api.listKernelMeshDevices.mockResolvedValue([])
    api.listKernelMeshPaths.mockResolvedValue([
      { id: 1, source: 'node:proxy-1', source_name: 'edge', region_id: 1, target_kind: 'peer', target: 'node:proxy-2', target_name: 'home',
        via: [{ entry: 'node:proxy-3', name: 'hop', address: '10.150.0.3' }], warnings: [],
        status: { state: 'first_hop_only', reason: 'unreachable', unreachable: '10.150.0.3' } },
      { id: 2, source: 'node:proxy-1', source_name: 'edge', region_id: 1, target_kind: 'subnet', target: '192.168.50.0/24', target_name: '192.168.50.0/24',
        via: [{ entry: 'node:proxy-9', name: '', address: '' }, { entry: 'node:proxy-3', name: 'hop', address: '10.150.0.3' }], warnings: ['path_member_missing'], status: null },
      { id: 3, source: 'device:4', source_name: 'router', region_id: 1, target_kind: 'peer', target: 'node:proxy-2', target_name: 'home',
        via: [{ entry: 'node:proxy-3', name: 'hop', address: '10.150.0.3' }], warnings: ['path_unsupported'],
        status: { state: 'fallback', reason: 'other_reason', unreachable: null } }
    ])
    const wrapper = mount(MeshPaths, { props: { regions: REGIONS, members }, attachTo: document.body })
    await flushPromises()
    const text = wrapper.get('[data-testid="mesh-path-table"]').text()
    expect(text).toContain('仅保证首段')
    expect(text).toContain('途经节点无法连接')
    expect(text).toContain('无法连接：hop')
    expect(text).toContain('192.168.50.0/24')
    expect(text).toContain('node:proxy-9 → hop')
    expect(text).toContain('尚未上报')
    expect(text).toContain('成员缺失，未下发')
    expect(text).toContain('已回落')
    expect(text).toContain('other_reason')
    expect(text).toContain('内核不支持')
    wrapper.unmount()
  })

  it('saves a custom path through a full node', async () => {
    const members = [
      { node_ref: 'proxy-1', node_name: 'edge', address: '10.150.0.1', region: REGIONS[0] },
      { node_ref: 'proxy-2', node_name: 'home', address: '10.150.0.2', region: REGIONS[0] },
      { node_ref: 'proxy-3', node_name: 'paris', address: '10.152.0.1', region: REGIONS[1] }
    ]
    api.listKernelMeshDevices.mockResolvedValue([{ id: 4, region_id: 1, hostname: 'router', role: 'full', address: '10.150.0.9' }, { id: 5, region_id: 1, hostname: 'phone', role: 'access', address: '10.150.128.0' }])
    api.listKernelMeshPaths.mockResolvedValue([])
    api.saveKernelMeshPath.mockResolvedValue({ id: 1 })
    const wrapper = mount(MeshPaths, { props: { regions: REGIONS, members }, attachTo: document.body })
    await flushPromises()
    await wrapper.get('[data-testid="mesh-path-add"]').trigger('click')
    await flushPromises()
    const form = document.querySelector('[data-testid="mesh-path-form"]')
    const via = form.querySelector('textarea')
    expect(form.textContent).toContain('router = device:4')
    expect(form.textContent).not.toContain('paris')
    expect(form.textContent).not.toContain('phone')
    via.value = 'device:4'
    via.dispatchEvent(new Event('input'))
    await flushPromises()
    document.querySelector('[data-testid="mesh-path-save"]').click()
    await flushPromises()
    expect(api.saveKernelMeshPath).toHaveBeenCalledWith(null, { source: 'node:proxy-1', target: 'node:proxy-2', via: ['device:4'] })
    expect(wrapper.emitted().changed).toBeTruthy()
    wrapper.unmount()
  })
  describe('legacy delivery members', () => {
    const memberRow = (extra = {}) => ({
      id: 1, legacy_id: 1, node_ref: 'proxy-1', node_name: 'edge', address: '10.126.0.7', state: 'active', phase: null,
      added_at: '2026-11-29T08:00:00Z', migrate_requested_at: null, migrated_at: null, region_id: 1, region_code: 'cn', platform: 'linux', reported: true, ...extra
    })
    async function openMembers(rows) {
      api.listKernelMeshLegacyNetworks.mockResolvedValue([legacyNetwork()])
      api.listKernelMeshLegacyMembers.mockResolvedValue(rows)
      const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
      await flushPromises()
      const table = wrapper.findComponent(UiDataTable)
      await table.props('rowActions')(table.props('rows')[0]).find(item => item.key === 'members').onSelect()
      await flushPromises()
      return { wrapper, sheet: wrapper.findComponent(MeshLegacyMembers) }
    }

    it('lists the members with their state, address and the replacing phase', async () => {
      const { wrapper } = await openMembers([
        memberRow(),
        memberRow({ id: 2, node_ref: 'proxy-2', node_name: 'home', address: '10.126.0.8', state: 'migrating_out', phase: 'replacing', platform: 'windows' }),
        memberRow({ id: 3, node_ref: 'proxy-4', node_name: 'extra', address: '10.126.0.9', state: 'migrated', migrated_at: '2026-11-29T09:00:00Z' })
      ])
      expect(api.listKernelMeshLegacyMembers).toHaveBeenCalledWith(1)
      const text = document.querySelector('[data-testid="mesh-legacy-members-table"]').textContent
      for (const part of ['edge', '10.126.0.7', '下发中', '迁出中', '已迁出', '正在取代本机的同名旧网络', '该节点上报的系统为 windows']) expect(text).toContain(part)
      wrapper.unmount()
    })

    it('adds a node with its address, and several from lines', async () => {
      api.addKernelMeshLegacyMembers.mockResolvedValue([])
      const { wrapper, sheet } = await openMembers([])
      sheet.vm.node = 'proxy-3'
      sheet.vm.address = '10.126.0.20'
      document.querySelector('[data-testid="mesh-legacy-members-add"]').click()
      await flushPromises()
      expect(api.addKernelMeshLegacyMembers).toHaveBeenLastCalledWith(1, [{ node_ref: 'proxy-3', address: '10.126.0.20' }])
      expect(wrapper.emitted().changed).toBeTruthy()

      // A line without an address sends nothing; valid lines go in one request.
      api.addKernelMeshLegacyMembers.mockClear()
      sheet.vm.batch = 'proxy-3'
      document.querySelector('[data-testid="mesh-legacy-members-batch-add"]').click()
      await flushPromises()
      expect(api.addKernelMeshLegacyMembers).not.toHaveBeenCalled()
      sheet.vm.batch = 'proxy-3 10.126.0.20\nproxy-4, 10.126.0.21\n'
      document.querySelector('[data-testid="mesh-legacy-members-batch-add"]').click()
      await flushPromises()
      expect(api.addKernelMeshLegacyMembers).toHaveBeenCalledWith(1, [{ node_ref: 'proxy-3', address: '10.126.0.20' }, { node_ref: 'proxy-4', address: '10.126.0.21' }])
      wrapper.unmount()
    })

    it('shows the refusal of an add', async () => {
      api.addKernelMeshLegacyMembers.mockRejectedValue({ response: { status: 409, data: { error: { code: 'mesh_conflict', message: 'the node is in the delivery set of another legacy network' } } } })
      const { wrapper, sheet } = await openMembers([])
      sheet.vm.node = 'proxy-3'
      sheet.vm.address = '10.126.0.20'
      document.querySelector('[data-testid="mesh-legacy-members-add"]').click()
      await flushPromises()
      expect(document.body.textContent).toContain('the node is in the delivery set of another legacy network')
      wrapper.unmount()
    })

    it('migrates the selected members out only after the confirmation states what follows', async () => {
      const confirms = answerConfirms(false)
      api.migrateOutKernelMeshLegacyMembers.mockResolvedValue([])
      const { wrapper, sheet } = await openMembers([
        memberRow(),
        memberRow({ id: 2, node_ref: 'proxy-2', node_name: 'home', address: '10.126.0.8' }),
        memberRow({ id: 3, node_ref: 'proxy-4', node_name: 'extra', address: '10.126.0.9', state: 'migrating_out' })
      ])
      const migrate = document.querySelector('[data-testid="mesh-legacy-members-migrate"]')
      expect(migrate.disabled).toBe(true)
      document.querySelector('[data-testid="mesh-legacy-member-select-proxy-1"]').click()
      document.querySelector('[data-testid="mesh-legacy-member-select-proxy-2"]').click()
      await flushPromises()
      expect(sheet.vm.selected).toEqual(['proxy-1', 'proxy-2'])
      // A member that is migrating out cannot be selected again.
      expect(document.querySelector('[data-testid="mesh-legacy-member-select-proxy-4"]').hasAttribute('disabled')).toBe(true)
      migrate.click()
      await flushPromises()
      expect(confirms.last().tone).toBe('danger')
      for (const part of ['离开旧网络 Old Net', '连接会中断', 'Agent 不会再并回本机的同名项']) expect(confirms.last().message).toContain(part)
      // Declined: nothing is sent.
      expect(api.migrateOutKernelMeshLegacyMembers).not.toHaveBeenCalled()
      confirms.answer(true)
      migrate.click()
      await flushPromises()
      expect(api.migrateOutKernelMeshLegacyMembers).toHaveBeenCalledWith(1, ['proxy-1', 'proxy-2'])
      expect(wrapper.emitted().changed).toBeTruthy()
      wrapper.unmount()
    })

    it('words the refusals of a member change from their error code', async () => {
      const refusal = code => ({ response: { status: 409, data: { error: { code, message: 'server text' } } } })
      api.addKernelMeshLegacyMembers.mockRejectedValue(refusal('legacy_member_address_mismatch'))
      const { wrapper, sheet } = await openMembers([])
      sheet.vm.node = 'proxy-3'
      sheet.vm.address = '10.126.0.20'
      document.querySelector('[data-testid="mesh-legacy-members-add"]').click()
      await flushPromises()
      expect(document.body.textContent).toContain('将以上报的地址为准')
      expect(document.body.textContent).not.toContain('server text')

      const confirms = answerConfirms(true)
      for (const [code, part] of [
        ['legacy_bridge_cannot_migrate', '桥接节点不能单独迁出'],
        ['legacy_migrate_region_not_running', '最近 3 分钟内的上报'],
        ['legacy_migrate_needs_keep', 'mesh_legacy_keep'],
        ['legacy_migrate_name_ambiguous', '多个旧网络与该节点上本机网络的名称相同']
      ]) {
        api.migrateOutKernelMeshLegacyMembers.mockRejectedValue(refusal(code))
        sheet.vm.selected = ['proxy-1']
        // The migrate button stays disabled until the selection has rendered.
        await flushPromises()
        document.querySelector('[data-testid="mesh-legacy-members-migrate"]').click()
        await flushPromises()
        expect(confirms.errors.at(-1).message).toContain(part)
        expect(confirms.errors.at(-1).message).not.toContain('server text')
      }
      // A code the panel has no copy for shows the answer's own message.
      api.addKernelMeshLegacyMembers.mockRejectedValue(refusal('mesh_conflict'))
      document.querySelector('[data-testid="mesh-legacy-members-add"]').click()
      await flushPromises()
      expect(document.body.textContent).toContain('server text')
      wrapper.unmount()
    })

    it('starts the replace path for a node that is no member yet, with an optional address', async () => {
      const confirms = answerConfirms(true)
      api.migrateOutKernelMeshLegacyMembers.mockResolvedValue([])
      const { wrapper, sheet } = await openMembers([])
      document.querySelector('[data-testid="mesh-legacy-members-replace"]').click()
      await flushPromises()
      expect(api.migrateOutKernelMeshLegacyMembers).not.toHaveBeenCalled()
      sheet.vm.replaceNode = 'proxy-3'
      document.querySelector('[data-testid="mesh-legacy-members-replace"]').click()
      await flushPromises()
      expect(confirms.last().tone).toBe('danger')
      expect(api.migrateOutKernelMeshLegacyMembers).toHaveBeenLastCalledWith(1, ['proxy-3'])
      sheet.vm.replaceNode = 'proxy-4'
      sheet.vm.replaceAddress = '10.126.0.30'
      document.querySelector('[data-testid="mesh-legacy-members-replace"]').click()
      await flushPromises()
      expect(api.migrateOutKernelMeshLegacyMembers).toHaveBeenLastCalledWith(1, ['proxy-4'], '10.126.0.30')
      wrapper.unmount()
    })

    it('takes a member out of a replacing phase that does not end', async () => {
      const confirms = answerConfirms(true)
      api.cancelReplaceKernelMeshLegacyMembers.mockResolvedValue([])
      const { wrapper } = await openMembers([
        memberRow({ id: 2, node_ref: 'proxy-2', node_name: 'home', address: '10.126.0.8', state: 'migrating_out', phase: 'replacing' }),
        memberRow({ id: 3, node_ref: 'proxy-4', node_name: 'extra', address: '10.126.0.9', state: 'migrating_out', phase: null })
      ])
      expect(document.querySelector('[data-testid="mesh-legacy-member-cancel-replace-proxy-4"]')).toBeNull()
      document.querySelector('[data-testid="mesh-legacy-member-cancel-replace-proxy-2"]').click()
      await flushPromises()
      expect(confirms.last().message).toContain('不会撤下')
      expect(api.cancelReplaceKernelMeshLegacyMembers).toHaveBeenCalledWith(1, ['proxy-2'])
      expect(wrapper.emitted().changed).toBeTruthy()
      wrapper.unmount()
    })

    it('says why a replacement does not end, from the reason of the Agent alert', async () => {
      const { wrapper } = await openMembers([
        memberRow({ id: 2, node_ref: 'proxy-2', node_name: 'home', address: '10.126.0.8', state: 'migrating_out', phase: 'replacing', unmanaged_reason: 'name_taken' }),
        memberRow({ id: 3, node_ref: 'proxy-4', node_name: 'extra', address: '10.126.0.9', state: 'migrating_out', phase: 'replacing', unmanaged_reason: 'something_new' }),
        memberRow({ id: 4, node_ref: 'proxy-5', node_name: 'plain', address: '10.126.0.10', state: 'active', unmanaged_reason: 'name_taken' })
      ])
      const reasons = [...document.querySelectorAll('[data-testid="mesh-legacy-member-reason"]')].map(node => node.textContent)
      expect(reasons).toHaveLength(1)
      expect(reasons[0]).toContain('同名网络')
      wrapper.unmount()
    })

    it('offers no member change while the network is being decommissioned', async () => {
      api.listKernelMeshLegacyNetworks.mockResolvedValue([legacyNetwork({ decommission_state: 'withdrawing' })])
      api.listKernelMeshLegacyMembers.mockResolvedValue([])
      const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
      await flushPromises()
      const table = wrapper.findComponent(UiDataTable)
      await table.props('rowActions')(table.props('rows')[0]).find(item => item.key === 'members').onSelect()
      await flushPromises()
      expect(document.querySelector('[data-testid="mesh-legacy-members-locked"]')).not.toBeNull()
      for (const id of ['add-form', 'batch-form', 'replace-form']) expect(document.querySelector(`[data-testid="mesh-legacy-members-${id}"]`)).toBeNull()
      wrapper.unmount()
    })

    it('words the confirmation in English', async () => {
      await setLocale('en')
      const confirms = answerConfirms(false)
      const { wrapper, sheet } = await openMembers([memberRow()])
      sheet.vm.selected = ['proxy-1']
      await flushPromises()
      document.querySelector('[data-testid="mesh-legacy-members-migrate"]').click()
      await flushPromises()
      for (const part of ['leave the legacy network Old Net', 'connections in the legacy network break', 'will not merge the local item of the same name back']) expect(confirms.last().message).toContain(part)
      wrapper.unmount()
    })
  })
  describe('legacy progress and decommission', () => {
    const progressBody = (extra = {}) => ({
      bridges: 2,
      migrated: 5,
      still: {
        online: 1,
        offline: 1,
        items: [
          { address: '10.126.0.7', node_ref: 'proxy-2', node_name: 'home', last_seen_at: '2026-11-29T08:00:00Z', online: true, migrating_out: true, local: false },
          { address: '10.126.0.30', node_ref: '', node_name: '', last_seen_at: '2026-11-28T08:00:00Z', online: false, migrating_out: false, local: true }
        ]
      },
      total: 7,
      local_unlisted: 2,
      incomplete: true,
      ...extra
    })
    const decommissionBody = (extra = {}) => ({
      decommission_state: '',
      conditions: [
        { code: 'bridges_present', met: true },
        { code: 'bridges_reporting', met: true },
        { code: 'no_members_remaining', met: false },
        { code: 'statistics_complete', met: false }
      ],
      met: false,
      ready_since: null,
      ready_at: null,
      ready: false,
      decommission_requested_at: null,
      key_deleted_at: null,
      recent_members: [{ address: '10.126.0.7', node_ref: 'proxy-2', node_name: 'home', source: 'report', first_seen_at: '2026-11-29T08:00:00Z', last_seen_at: '2026-11-29T08:00:00Z' }],
      offline_nodes: [{ node_ref: 'proxy-3', node_name: 'far', role: 'member', last_report_at: null }],
      pending_nodes: [],
      ...extra
    })
    async function openProgress(progress, decommission, networkExtra = {}) {
      api.listKernelMeshLegacyNetworks.mockResolvedValue([legacyNetwork(networkExtra)])
      api.getKernelMeshLegacyProgress.mockResolvedValue(progress)
      api.getKernelMeshLegacyDecommission.mockResolvedValue(decommission)
      const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
      await flushPromises()
      const table = wrapper.findComponent(UiDataTable)
      await table.props('rowActions')(table.props('rows')[0]).find(item => item.key === 'progress').onSelect()
      await flushPromises()
      return wrapper
    }
    const text = testid => document.querySelector(`[data-testid="${testid}"]`)?.textContent.trim()

    it('shows the figures, the flags and the incomplete statistics', async () => {
      const wrapper = await openProgress(progressBody(), decommissionBody())
      expect(api.getKernelMeshLegacyProgress).toHaveBeenCalledWith(1)
      expect(text('mesh-legacy-progress-migrated')).toBe('5')
      expect(text('mesh-legacy-progress-online')).toBe('1')
      expect(text('mesh-legacy-progress-offline')).toBe('1')
      expect(text('mesh-legacy-progress-total')).toBe('7')
      expect(text('mesh-legacy-progress-bridges')).toBe('2')
      expect(text('mesh-legacy-progress-unlisted')).toContain('2')
      expect(text('mesh-legacy-progress-incomplete')).toContain('统计不完整')
      const table = text('mesh-legacy-progress-table')
      for (const part of ['10.126.0.7', 'home', '迁出中', '原版节点', '本机保留']) expect(table).toContain(part)
      wrapper.unmount()
    })

    it('shows each condition and keeps the decommissioning off until the 24 hours are met', async () => {
      const wrapper = await openProgress(progressBody({ incomplete: false, local_unlisted: 0 }), decommissionBody())
      expect(text('mesh-legacy-condition-bridges_present')).toContain('已满足')
      expect(text('mesh-legacy-condition-no_members_remaining')).toContain('未满足')
      expect(document.querySelector('[data-testid="mesh-legacy-decommission-start"]').disabled).toBe(true)
      expect(document.querySelector('[data-testid="mesh-legacy-progress-incomplete"]')).toBeNull()
      wrapper.unmount()
    })

    it('asks first, with the members and the offline nodes, and confirms the decommissioning', async () => {
      const confirms = answerConfirms(false)
      api.decommissionKernelMeshLegacyNetwork.mockResolvedValue({})
      const ready = decommissionBody({ ready: true, met: true, ready_since: '2026-11-28T08:00:00Z', ready_at: '2026-11-29T08:00:00Z' })
      const wrapper = await openProgress(progressBody(), ready)
      const start = document.querySelector('[data-testid="mesh-legacy-decommission-start"]')
      expect(start.disabled).toBe(false)
      start.click()
      await flushPromises()
      expect(confirms.last().tone).toBe('danger')
      for (const part of ['离开旧网络 Old Net', '已撤下名单', '10.126.0.7 (home)', 'far', '此前可以回退']) expect(confirms.last().message).toContain(part)
      expect(api.decommissionKernelMeshLegacyNetwork).not.toHaveBeenCalled()
      confirms.answer(true)
      start.click()
      await flushPromises()
      expect(api.decommissionKernelMeshLegacyNetwork).toHaveBeenCalledWith(1)
      expect(wrapper.emitted().changed).toBeTruthy()
      wrapper.unmount()
    })

    it('words a refusal of the decommissioning from its code', async () => {
      const confirms = answerConfirms(true)
      api.decommissionKernelMeshLegacyNetwork.mockRejectedValue({ response: { status: 409, data: { error: { code: 'legacy_decommission_not_ready', message: 'server text' } } } })
      const wrapper = await openProgress(progressBody(), decommissionBody({ ready: true }))
      document.querySelector('[data-testid="mesh-legacy-decommission-start"]').click()
      await flushPromises()
      expect(confirms.errors.at(-1).message).toBe('下线条件尚未连续满足 24 小时。')
      wrapper.unmount()
    })

    it('lists the nodes still to confirm while withdrawing and cancels', async () => {
      const confirms = answerConfirms(true)
      api.cancelKernelMeshLegacyDecommission.mockResolvedValue({})
      const withdrawing = decommissionBody({
        decommission_state: 'withdrawing',
        conditions: [],
        pending_nodes: [{ node_ref: 'proxy-1', node_name: 'edge', role: 'bridge', last_report_at: null }]
      })
      const wrapper = await openProgress(progressBody(), withdrawing, { decommission_state: 'withdrawing' })
      expect(text('mesh-legacy-decommission-pending')).toContain('edge')
      expect(document.querySelector('[data-testid="mesh-legacy-decommission-start"]')).toBeNull()
      document.querySelector('[data-testid="mesh-legacy-decommission-cancel"]').click()
      await flushPromises()
      expect(confirms.last().message).toContain('24 小时重新计时')
      expect(api.cancelKernelMeshLegacyDecommission).toHaveBeenCalledWith(1)
      wrapper.unmount()
    })

    describe('stopping to wait for nodes', () => {
      const withdrawing = () => decommissionBody({
        decommission_state: 'withdrawing',
        conditions: [],
        pending_nodes: [
          { node_ref: 'proxy-1', node_name: 'edge', role: 'bridge', last_report_at: null },
          { node_ref: 'proxy-3', node_name: 'far', role: 'member', last_report_at: null }
        ]
      })
      const drop = testid => document.querySelector(`[data-testid="${testid}"]`)

      it('drops one node after a dangerous confirmation that states what follows', async () => {
        const confirms = answerConfirms(false)
        api.dropKernelMeshLegacyDecommissionNodes.mockResolvedValue({})
        const wrapper = await openProgress(progressBody(), withdrawing(), { decommission_state: 'withdrawing' })
        expect(drop('mesh-legacy-pending-drop-selected').disabled).toBe(true)
        drop('mesh-legacy-pending-drop-proxy-3').click()
        await flushPromises()
        expect(confirms.last().tone).toBe('danger')
        for (const part of ['不再等待', 'far', '密钥会立即删除', '无法再恢复', '下次应用新配置']) expect(confirms.last().message).toContain(part)
        expect(api.dropKernelMeshLegacyDecommissionNodes).not.toHaveBeenCalled()
        confirms.answer(true)
        drop('mesh-legacy-pending-drop-proxy-3').click()
        await flushPromises()
        expect(api.dropKernelMeshLegacyDecommissionNodes).toHaveBeenCalledWith(1, ['proxy-3'])
        expect(wrapper.emitted().changed).toBeTruthy()
        wrapper.unmount()
      })

      it('drops the selected nodes together', async () => {
        const confirms = answerConfirms(true)
        api.dropKernelMeshLegacyDecommissionNodes.mockResolvedValue({})
        const wrapper = await openProgress(progressBody(), withdrawing(), { decommission_state: 'withdrawing' })
        for (const ref of ['proxy-1', 'proxy-3']) {
          drop(`mesh-legacy-pending-select-${ref}`).click()
          await flushPromises()
        }
        const selected = drop('mesh-legacy-pending-drop-selected')
        expect(selected.disabled).toBe(false)
        expect(selected.textContent).toContain('2')
        selected.click()
        await flushPromises()
        expect(confirms.last().title).toContain('2')
        expect(api.dropKernelMeshLegacyDecommissionNodes).toHaveBeenCalledWith(1, ['proxy-1', 'proxy-3'])
        wrapper.unmount()
      })

      it('words a refusal and shows the real state again', async () => {
        const confirms = answerConfirms(true)
        api.dropKernelMeshLegacyDecommissionNodes.mockRejectedValue({ response: { status: 409, data: { error: { code: 'mesh_conflict', message: 'proxy-3 is not waited for' } } } })
        const wrapper = await openProgress(progressBody(), withdrawing(), { decommission_state: 'withdrawing' })
        const loads = api.getKernelMeshLegacyDecommission.mock.calls.length
        drop('mesh-legacy-pending-drop-proxy-3').click()
        await flushPromises()
        expect(confirms.errors.at(-1).message).toContain('列表已刷新')
        expect(confirms.errors.at(-1).message).toContain('proxy-3 is not waited for')
        expect(api.getKernelMeshLegacyDecommission.mock.calls.length).toBeGreaterThan(loads)
        api.dropKernelMeshLegacyDecommissionNodes.mockRejectedValue({ response: { status: 409, data: { error: { code: 'legacy_decommission_done', message: 'server text' } } } })
        drop('mesh-legacy-pending-drop-proxy-1').click()
        await flushPromises()
        expect(confirms.errors.at(-1).message).toBe('该旧网络已下线且密钥已删除，无法回退。')
        wrapper.unmount()
      })
    })

    it('says when the network is decommissioned, and allows the deletion only then', async () => {
      const wrapper = await openProgress(progressBody(), decommissionBody({ decommission_state: 'done', conditions: [], key_deleted_at: '2026-11-29T09:00:00Z' }), { decommission_state: 'done', can_delete: true })
      expect(text('mesh-legacy-decommission-done')).toContain('密钥已于')
      const table = wrapper.findComponent(UiDataTable)
      expect(table.props('rowActions')(table.props('rows')[0]).find(item => item.key === 'delete').disabled).toBe(false)
      wrapper.unmount()
    })

    it('disables the deletion of a network that was delivered and is not decommissioned', async () => {
      api.listKernelMeshLegacyNetworks.mockResolvedValue([legacyNetwork({ can_delete: false })])
      const wrapper = mount(MeshLegacy, { props: { regions: REGIONS, members: LEGACY_MEMBERS }, attachTo: document.body })
      await flushPromises()
      const table = wrapper.findComponent(UiDataTable)
      expect(table.props('rowActions')(table.props('rows')[0]).find(item => item.key === 'delete')).toMatchObject({ disabled: true, label: '删除（请先下线）' })
      wrapper.unmount()
    })
  })
})
