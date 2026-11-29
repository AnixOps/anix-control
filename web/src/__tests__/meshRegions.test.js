import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { setLocale } from '@/i18n'

// 组网: the regions and the nodes in them with their reported status, and
// the notice in a build without the mesh.

const api = vi.hoisted(() => ({
  listKernelMeshRegions: vi.fn(),
  getKernelAdminNodes: vi.fn(),
  saveKernelMeshRegion: vi.fn(),
  deleteKernelMeshRegion: vi.fn(),
  addKernelMeshMember: vi.fn(),
  updateKernelMeshMember: vi.fn(),
  removeKernelMeshMember: vi.fn(),
  getKernelMeshSummary: vi.fn()
}))
const router = vi.hoisted(() => ({ push: vi.fn() }))

vi.mock('@/api/kernel', async importOriginal => ({ ...(await importOriginal()), ...api }))
vi.mock('vue-router', async importOriginal => ({ ...(await importOriginal()), useRouter: () => router, useRoute: () => ({ query: {}, params: {}, path: '/' }) }))

const MeshRegions = (await import('@/views/admin/forward/MeshRegions.vue')).default

const fresh = () => new Date(Date.now() - 10_000).toISOString()

describe('MeshRegions', () => {
  beforeEach(async () => {
    await setLocale('zh-CN')
    Object.values(api).forEach(fn => fn.mockReset())
    api.getKernelMeshSummary.mockResolvedValue({ settings: {}, pools: [], pending_changes: 0 })
    api.getKernelAdminNodes.mockResolvedValue({ list: [{ id: 1, name: 'hk-01', host: 'hk.example.com' }, { id: 2, name: 'jp-01' }] })
  })

  it('lists the regions and the nodes with their status', async () => {
    api.listKernelMeshRegions.mockResolvedValue([
      { id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16', enabled: true, members: [
        { id: 11, node_ref: 'proxy-1', node_name: 'hk-01', address: '10.150.0.1', home: true, boundary: true,
          status: { networks: [{ id: 'cn', running: false, alerts: [{ code: 'address_unmanaged' }] }] }, status_received_at: fresh() }
      ] },
      { id: 2, code: 'eu', name: '欧洲', cidr: '10.152.0.0/16', enabled: false, members: [
        { id: 21, node_ref: 'proxy-1', address: '10.152.0.1', home: false }
      ] }
    ])
    const wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    const regions = wrapper.get('[data-testid="mesh-region-table"]').text()
    expect(regions).toContain('10.150.0.0/16')
    expect(regions).toContain('边界节点少于两台')
    expect(regions).toContain('未启用')
    const members = wrapper.get('[data-testid="mesh-member-table"]').text()
    expect(members).toContain('中国大陆 · 10.150.0.1')
    expect(members).toContain('欧洲 · 10.152.0.1')
    expect(members).toContain('未运行')
    expect(members).toContain('地址未受管')
    wrapper.unmount()
  })

  it('marks an enabled region whose network key cannot be opened, in both languages', async () => {
    api.listKernelMeshRegions.mockResolvedValue([
      { id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16', enabled: true, warnings: ['secret_unavailable'], members: [] },
      { id: 2, code: 'eu', name: '欧洲', cidr: '10.152.0.0/16', enabled: true, warnings: [], members: [] }
    ])
    let wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    expect(wrapper.findAll('[data-testid="mesh-region-secret-unavailable"]')).toHaveLength(1)
    expect(wrapper.get('[data-testid="mesh-region-table"]').text()).toContain('网络密钥不可用')
    wrapper.unmount()

    await setLocale('en')
    wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    expect(wrapper.get('[data-testid="mesh-region-table"]').text()).toContain('Network key unavailable')
    wrapper.unmount()
    await setLocale('zh-CN')
  })

  it('explains how to finish a pending takeover', async () => {
    api.listKernelMeshRegions.mockResolvedValue([
      { id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16', enabled: true, members: [
        { id: 11, node_ref: 'proxy-1', node_name: 'hk-01', address: '10.150.0.1', home: true, boundary: true,
          status: { networks: [{ id: 'cn', running: false, alerts: [{ code: 'takeover_pending' }] }] }, status_received_at: fresh() }
      ] }
    ])
    const wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    const members = wrapper.get('[data-testid="mesh-member-table"]').text()
    expect(members).toContain('等待接管现有组网程序')
    expect(wrapper.get('[data-testid="mesh-takeover-help"]').text()).toContain('Agent 暂不应用组网配置')
    expect(wrapper.get('[data-testid="mesh-takeover-help"]').text()).toContain('以 root 执行')
    expect(wrapper.get('[data-testid="mesh-takeover-help"]').text()).toContain('anix-agent mesh takeover --service anixops-mesh.service --process anixops-mesh')
    wrapper.unmount()
  })

  const UNREADABLE = 'the local legacy configuration cannot be read by the Agent; run anix-agent mesh takeover as root'
  const NAME_TAKEN = "a local legacy network has this name; the panel's network is not applied"
  const KEPT = 'Old Net'

  it('shows the kept local legacy networks and the unreadable configuration warning', async () => {
    api.listKernelMeshRegions.mockResolvedValue([
      { id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16', enabled: true, members: [
        { id: 11, node_ref: 'proxy-1', node_name: 'hk-01', address: '10.150.0.1', home: true, boundary: true, warnings: [], delivered_ids: ['cn'],
          local_legacy: [
            { id: 'legacy-local', name: 'Old Net', running: true, address: '10.126.0.7/16', refused: false, alerts: [{ code: 'legacy_network_unmanaged', detail: KEPT, reason: 'kept' }] },
            { id: 'legacy-local-2', running: false, address: '10.130.0.7/16', refused: true, alerts: [] }
          ],
          status: { networks: [{ id: 'cn', running: true }, { id: 'legacy-local', running: true, alerts: [{ code: 'legacy_network_unmanaged' }] }] }, status_received_at: fresh() },
        { id: 12, node_ref: 'proxy-2', node_name: 'jp-01', address: '10.150.0.2', home: true, boundary: false, warnings: ['local_legacy_config_unreadable'], local_legacy: [], delivered_ids: ['cn'],
          status: { networks: [{ id: 'cn', running: true, alerts: [{ code: 'legacy_network_unmanaged', detail: UNREADABLE, reason: 'config_permission' }] }] }, status_received_at: fresh() }
      ] }
    ])
    const wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    const members = wrapper.get('[data-testid="mesh-member-table"]').text()
    expect(members).toContain('本地保留的旧网络')
    expect(members).toContain('请在「旧网络」中录入同名旧网络（网络名：Old Net）。下发集合上线前，只有确定由该节点担任桥接时才加为桥接，否则保持现状，旧网络照常运行。')
    // Without a name the parenthetical is left out.
    expect(members).toContain('请在「旧网络」中录入同名旧网络。下发集合上线前')
    expect(members).toContain('10.126.0.7/16')
    expect(members).toContain('10.130.0.7/16')
    expect(members).toContain('内核拒收，未应用')
    expect(members.match(/内核拒收，未应用/g)).toHaveLength(1)
    expect(members).toContain('本机旧网络配置无法读取')
    expect(wrapper.findAll('[data-testid="mesh-local-legacy"]')).toHaveLength(1)
    expect(wrapper.findAll('[data-testid="mesh-local-legacy-item"]')).toHaveLength(2)
    expect(wrapper.find(`[title="${UNREADABLE}"]`).exists()).toBe(true)
    expect(members).not.toContain('legacy_network_unmanaged')
    wrapper.unmount()
  })

  it('shows a delivered network held back by a kept port as a danger badge without the takeover hint', async () => {
    api.listKernelMeshRegions.mockResolvedValue([
      { id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16', enabled: true, members: [
        { id: 11, node_ref: 'proxy-1', node_name: 'hk-01', address: '10.150.0.1', home: true, boundary: true, warnings: ['local_legacy_port_conflict'], local_legacy: [], delivered_ids: ['cn'],
          status: { networks: [{ id: 'cn', running: false, alerts: [{ code: 'legacy_network_unmanaged', detail: '11010', reason: 'port_conflict' }] }] }, status_received_at: fresh() },
        { id: 12, node_ref: 'proxy-2', node_name: 'jp-01', address: '10.150.0.2', home: true, boundary: false, warnings: ['local_legacy_unmanaged'], local_legacy: [], delivered_ids: ['cn'],
          status: { networks: [{ id: 'cn', running: true, alerts: [{ code: 'legacy_network_unmanaged', detail: '11010' }] }] }, status_received_at: fresh() }
      ] }
    ])
    const wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    const members = wrapper.get('[data-testid="mesh-member-table"]').text()
    expect(members).toContain('与本机保留的旧网络端口冲突（端口 11010），面板网络暂缓。请为该节点改用过渡端口，或修改冲突端口。')
    expect(members).toContain('本机旧网络未受管（原因未知）')
    expect(members).not.toContain('本机旧网络配置无法读取')
    expect(members).not.toContain('mesh takeover')
    const badge = wrapper.findAll('span').find(node => node.text().startsWith('与本机保留的旧网络端口冲突'))
    expect(badge.classes().join(' ')).toMatch(/danger/)
    wrapper.unmount()
  })

  it('shows a delivered network held back by the name of a kept one as a danger badge with the Agent text', async () => {
    api.listKernelMeshRegions.mockResolvedValue([
      { id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16', enabled: true, members: [
        { id: 11, node_ref: 'proxy-1', node_name: 'hk-01', address: '10.150.0.1', home: true, boundary: true, warnings: ['local_legacy_name_taken'], local_legacy: [], delivered_ids: ['cn', 'old'],
          status: { networks: [{ id: 'cn', running: true }, { id: 'old', running: false, alerts: [{ code: 'legacy_network_unmanaged', detail: NAME_TAKEN, reason: 'name_taken' }] }] }, status_received_at: fresh() }
      ] }
    ])
    const wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    const members = wrapper.get('[data-testid="mesh-member-table"]').text()
    expect(members).toContain('与本机保留的旧网络同名，面板网络未应用')
    expect(members).not.toContain('本机旧网络配置无法读取')
    const badge = wrapper.find(`[title="${NAME_TAKEN.replace(/"/g, '&quot;')}"]`)
    expect(badge.exists()).toBe(true)
    expect(badge.classes().join(' ')).toMatch(/danger/)
    wrapper.unmount()
  })

  it('does not treat a panel network with a legacy-local id, or one of a disabled region, as a kept one', async () => {
    api.listKernelMeshRegions.mockResolvedValue([
      { id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16', enabled: true, members: [
        // The panel delivers a network whose id is legacy-local: it is the panel's, so the node is running.
        { id: 11, node_ref: 'proxy-1', node_name: 'hk-01', address: '10.150.0.1', home: true, boundary: true, warnings: [], local_legacy: [], delivered_ids: ['legacy-local'],
          status: { networks: [{ id: 'legacy-local', running: true }] }, status_received_at: fresh() },
        // A kept entry whose id the panel does not deliver (its region is disabled) stays out of the state.
        { id: 12, node_ref: 'proxy-2', node_name: 'jp-01', address: '10.150.0.2', home: true, boundary: false, warnings: [], delivered_ids: [],
          local_legacy: [{ id: 'legacy-local', running: true, address: '10.126.0.7/16', refused: false, alerts: [] }],
          status: { networks: [{ id: 'legacy-local', running: true }] }, status_received_at: fresh() }
      ] }
    ])
    const wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    const rows = wrapper.get('[data-testid="mesh-member-table"]').findAll('tbody tr')
    expect(rows[0].text()).toContain('运行中')
    expect(rows[0].text()).not.toContain('本地保留的旧网络')
    expect(rows[1].text()).toContain('本地保留的旧网络')
    expect(rows[1].text()).toContain('10.126.0.7/16')
    wrapper.unmount()
  })

  it('marks the running networks without forward secrecy', async () => {
    api.listKernelMeshRegions.mockResolvedValue([
      { id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16', enabled: true, members: [
        { id: 11, node_ref: 'proxy-1', node_name: 'hk-01', address: '10.150.0.1', home: true, boundary: true,
          status: { networks: [{ id: 'cn', running: true, forward_secrecy: false }] }, status_received_at: fresh() },
        { id: 12, node_ref: 'proxy-2', node_name: 'jp-01', address: '10.150.0.2', home: true, boundary: false,
          status: { networks: [{ id: 'cn', running: true, forward_secrecy: true }] }, status_received_at: fresh() }
      ] }
    ])
    const wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    const members = wrapper.get('[data-testid="mesh-member-table"]').text()
    expect(members.match(/未启用前向保密/g)).toHaveLength(1)
    expect(wrapper.find('[data-testid="mesh-migration-progress"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('says when the build has no mesh', async () => {
    api.listKernelMeshRegions.mockRejectedValue({ response: { status: 404, data: { error: { code: 'feature_disabled' } } } })
    const wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    expect(wrapper.text()).toContain('当前版本未提供组网功能。')
    expect(wrapper.find('[data-testid="mesh-region-add"]').exists()).toBe(false)
    wrapper.unmount()
  })
})
