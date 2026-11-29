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
    expect(wrapper.get('[data-testid="mesh-takeover-help"]').text()).toContain('anix-agent mesh takeover --service anixops-mesh.service --process anixops-mesh')
    wrapper.unmount()
  })

  it('shows the kept local legacy network and the unreadable configuration warning', async () => {
    api.listKernelMeshRegions.mockResolvedValue([
      { id: 1, code: 'cn', name: '中国大陆', cidr: '10.150.0.0/16', enabled: true, members: [
        { id: 11, node_ref: 'proxy-1', node_name: 'hk-01', address: '10.150.0.1', home: true, boundary: true, warnings: [],
          local_legacy: [{ id: 'legacy-local', running: true, address: '10.126.0.7/16', alerts: [{ code: 'legacy_network_unmanaged' }] }],
          status: { networks: [{ id: 'cn', running: true }, { id: 'legacy-local', running: true, alerts: [{ code: 'legacy_network_unmanaged' }] }] }, status_received_at: fresh() },
        { id: 12, node_ref: 'proxy-2', node_name: 'jp-01', address: '10.150.0.2', home: true, boundary: false, warnings: ['local_legacy_config_unreadable'], local_legacy: [],
          status: { networks: [{ id: 'cn', running: true, alerts: [{ code: 'legacy_network_unmanaged', detail: 'local configuration unreadable' }] }] }, status_received_at: fresh() }
      ] }
    ])
    const wrapper = mount(MeshRegions, { attachTo: document.body })
    await flushPromises()
    const members = wrapper.get('[data-testid="mesh-member-table"]').text()
    expect(members).toContain('本地保留的旧网')
    expect(members).toContain('该节点保留了本机安装器配置的旧网，面板未下发。')
    expect(members).toContain('10.126.0.7/16')
    expect(members).toContain('本机旧网配置无法读取')
    expect(wrapper.findAll('[data-testid="mesh-local-legacy"]')).toHaveLength(1)
    expect(members).not.toContain('legacy_network_unmanaged')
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
