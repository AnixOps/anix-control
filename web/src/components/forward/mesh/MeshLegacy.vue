<template>
  <UiSection :title="t('meshAddr.legacy.title')" :description="t('meshAddr.legacy.description')" heading-tag="h2" data-testid="mesh-legacy">
    <div class="mesh-toolbar">
      <span />
      <UiButton variant="primary" :icon="Plus" data-testid="mesh-legacy-add" @click="openNetwork(null)">{{ t('meshAddr.legacy.add') }}</UiButton>
    </div>
    <UiDataTable
      :columns="columns"
      :rows="networks || []"
      row-key="id"
      :label="t('meshAddr.legacy.title')"
      :row-label="row => row.name"
      :row-actions="actions"
      :loading="!networks && !loadError"
      :error="networks ? null : loadError"
      :error-title="t('meshAddr.legacy.loadFailed')"
      :empty-title="t('meshAddr.legacy.empty')"
      data-testid="mesh-legacy-table"
      @retry="load"
    >
      <template #cell-network="{ row }">
        <span class="mesh-cell">
          <span>{{ row.name }}</span>
          <span class="mesh-muted mesh-mono">{{ row.code }}</span>
        </span>
      </template>
      <template #cell-mode="{ row }">
        <span class="mesh-cell">
          <span>{{ row.secure_mode ? t('meshAddr.legacy.modeSecure') : t('meshAddr.legacy.modeDefault') }}</span>
          <span class="mesh-muted mesh-mono">{{ row.cipher }}</span>
          <span class="mesh-muted mesh-mono">{{ t('meshAddr.legacy.listenPortValue', { port: row.listen_port }) }}</span>
        </span>
      </template>
      <template #cell-cidr="{ row }">
        <span class="mesh-cell">
          <span class="mesh-mono">{{ row.cidr }}</span>
          <span v-for="subnet in row.subnets || []" :key="subnet" class="mesh-muted mesh-mono">{{ subnet }}</span>
        </span>
      </template>
      <template #cell-bridges="{ row }">
        <span class="mesh-cell">
          <span v-if="!(row.bridges || []).length" class="mesh-muted">{{ t('meshAddr.legacy.noBridges') }}</span>
          <span v-for="bridge in row.bridges || []" :key="bridge.id">
            {{ bridge.node_name || bridge.node_ref }} <span class="mesh-muted mesh-mono">{{ bridge.address }}</span>
          </span>
          <span v-for="entry in row.bridges_by_region || []" :key="entry.region_id" class="mesh-muted">
            {{ t('meshAddr.legacy.regionOnline', { region: regionName(entry.region_id) || entry.region_code, online: entry.online, total: entry.total }) }}
          </span>
        </span>
      </template>
      <template #cell-state="{ row }">
        <span class="mesh-badges">
          <UiBadge v-if="!(row.warnings || []).length && !(row.bridge_alerts || []).length" tone="success" :label="t('meshAddr.legacy.ok')" />
          <UiBadge
            v-for="alert in row.bridge_alerts || []"
            :key="`${alert.code}-${alert.region_id ?? 'none'}`"
            :tone="alert.code === 'legacy_bridge_missing' ? 'danger' : 'warning'"
            :label="alertLabel(alert)"
            data-testid="mesh-legacy-alert"
          />
          <UiBadge v-for="code in row.warnings || []" :key="code" tone="warning" :label="warningLabel(code)" />
        </span>
      </template>
    </UiDataTable>
  </UiSection>

  <MeshLocalLegacy :members="members" @changed="emit('changed')" />

  <MeshLegacyMembers :network="membersFor" :members="members" @close="membersForId = null" @changed="onMembersChanged" />

  <MeshLegacyProgress :network="progressFor" @close="progressForId = null" @changed="onMembersChanged" />

  <UiSheet :open="Boolean(form)" size="md" :title="form?.id ? t('meshAddr.legacy.editTitle', { name: form.original }) : t('meshAddr.legacy.addTitle')" :dismissible="!saving" @update:open="value => { if (!value) form = null }">
    <form v-if="form" class="mesh-form" novalidate data-testid="mesh-legacy-form" @submit.prevent="save">
      <UiTextField v-model="form.code" size="md" :label="t('meshAddr.legacy.code')" :help="t('meshAddr.legacy.codeHelp')" :disabled="Boolean(form.id)" required :error="form.errors.code" placeholder="old" />
      <UiTextField v-model="form.name" size="md" :label="t('meshAddr.legacy.name')" :help="form.id ? t('meshAddr.legacy.nameFixedHelp') : t('meshAddr.legacy.nameHelp')" :disabled="Boolean(form.id)" required :error="form.errors.name" data-testid="mesh-legacy-name" />
      <UiPasswordField v-model="form.secret" size="md" autocomplete="new-password" :label="t('meshAddr.legacy.secret')" :help="form.id ? t('meshAddr.legacy.secretEditHelp') : t('meshAddr.legacy.secretHelp')" :required="!form.id" :error="form.errors.secret" data-testid="mesh-legacy-secret" />
      <UiTextField v-model="form.listen_port" size="md" type="number" inputmode="numeric" :label="t('meshAddr.legacy.listenPort')" :help="t('meshAddr.legacy.listenPortHelp')" required :error="form.errors.listen_port" data-testid="mesh-legacy-port" />
      <UiSwitch v-model="form.secure_mode" :label="t('meshAddr.legacy.secureMode')" :description="t('meshAddr.legacy.secureModeHelp')" />
      <UiSelect v-model="form.cipher" size="md" :label="t('meshAddr.legacy.cipher')" :options="cipherOptions" required />
      <UiTextField v-model="form.cidr" size="md" :label="t('meshAddr.legacy.cidr')" :help="t('meshAddr.legacy.cidrHelp')" required :error="form.errors.cidr" placeholder="10.126.0.0/16" />
      <UiTextarea v-model="form.subnets" :rows="3" :label="t('meshAddr.legacy.subnets')" :help="t('meshAddr.legacy.subnetsHelp')" placeholder="192.168.50.0/24" />
      <UiTextarea v-model="form.peers" :rows="3" :label="t('meshAddr.legacy.peers')" :help="t('meshAddr.legacy.peersHelp')" placeholder="old.example.com:11010" />
      <p v-if="saveError" class="mesh-error" role="alert">{{ saveError }}</p>
    </form>
    <template #footer>
      <UiButton :disabled="saving" @click="form = null">{{ t('meshAddr.common.cancel') }}</UiButton>
      <UiButton variant="primary" :loading="saving" data-testid="mesh-legacy-save" @click="save">{{ t('meshAddr.common.save') }}</UiButton>
    </template>
  </UiSheet>

  <UiSheet :open="Boolean(bridgeForm)" size="md" :title="t('meshAddr.legacy.bridgeTitle', { name: bridgeForm?.name || '' })" :dismissible="!saving" @update:open="value => { if (!value) bridgeForm = null }">
    <form v-if="bridgeForm" class="mesh-form" novalidate data-testid="mesh-legacy-bridge-form" @submit.prevent="saveBridge">
      <UiSelect v-model="bridgeForm.node" size="md" :label="t('meshAddr.legacy.bridgeNode')" :help="t('meshAddr.legacy.bridgeNodeHelp')" :options="nodeOptions" required :error="bridgeForm.errors.node" />
      <UiTextField v-model="bridgeForm.address" size="md" :label="t('meshAddr.legacy.bridgeAddress')" :help="t('meshAddr.legacy.bridgeAddressHelp', { cidr: bridgeForm.cidr })" required :error="bridgeForm.errors.address" />
      <p v-if="saveError" class="mesh-error" role="alert">{{ saveError }}</p>
    </form>
    <template #footer>
      <UiButton :disabled="saving" @click="bridgeForm = null">{{ t('meshAddr.common.cancel') }}</UiButton>
      <UiButton variant="primary" :loading="saving" data-testid="mesh-legacy-bridge-save" @click="saveBridge">{{ t('meshAddr.common.save') }}</UiButton>
    </template>
  </UiSheet>
</template>

<script setup>
// 组网 → 旧网络 (spec section 15.11.3): networks of the previous
// implementation registered for a migration. The network key is entered once
// and kept sealed; only the bridge nodes chosen here are given it. An empty
// key on an edit leaves it unchanged, and no answer ever carries it.
import { computed, onMounted, ref } from 'vue'
import { ChartNoAxesColumn, Link2, Pencil, Plus, Trash2, Unlink, Users } from '@lucide/vue'
import { UiBadge, UiButton, UiDataTable, UiPasswordField, UiSection, UiSelect, UiSheet, UiSwitch, UiTextarea, UiTextField, useConfirm, useToast } from '@/ui'
import { useAppI18n } from '@/composables/useAppI18n'
import { addKernelMeshLegacyBridge, deleteKernelMeshLegacyNetwork, listKernelMeshLegacyNetworks, removeKernelMeshLegacyBridge, saveKernelMeshLegacyNetwork } from '@/api/kernel'
import { meshErrorMessage, meshErrorText } from '../meshModel'
import MeshLegacyMembers from './MeshLegacyMembers.vue'
import MeshLegacyProgress from './MeshLegacyProgress.vue'
import MeshLocalLegacy from './MeshLocalLegacy.vue'

const props = defineProps({
  regions: { type: Array, default: () => [] },
  // The nodes in the mesh: home memberships with node_ref, node_name and region.
  members: { type: Array, default: () => [] },
  // The saved mesh settings; their responder and transition ports are not offered as a listen port.
  settings: { type: Object, default: null }
})
const emit = defineEmits(['changed'])
const { t, te } = useAppI18n()
const toast = useToast()
const confirm = useConfirm()

const DEFAULT_LISTEN_PORT = 11011
const REGION_PORT = 11010
const CIPHERS = ['aes-gcm', 'aes-256-gcm', 'chacha20', 'none']
const networks = ref(null)
const loadError = ref(null)
const form = ref(null)
const bridgeForm = ref(null)
// The legacy network whose delivery set the members sheet shows (its id; the row is read again after a reload).
const membersForId = ref(null)
const membersFor = computed(() => (membersForId.value === null ? null : networks.value?.find(network => network.id === membersForId.value) || null))
// The legacy network whose migration progress and decommissioning the sheet shows.
const progressForId = ref(null)
const progressFor = computed(() => (progressForId.value === null ? null : networks.value?.find(network => network.id === progressForId.value) || null))
const saving = ref(false)
const saveError = ref('')

const MIN_BRIDGES = 2
// The number of designated bridge nodes of the (network, region) pair after
// adding (delta 1, a node) or removing (delta -1, a bridge) one:
// { region, count }, or null when the region of the node is unknown.
function designatedAfter(networkId, { nodeRef, bridge }, delta) {
  const network = networks.value?.find(entry => entry.id === networkId)
  const member = nodeRef ? props.members.find(entry => entry.node_ref === nodeRef) : null
  const regionId = bridge ? bridge.region_id : member?.region?.id
  if (!network || !regionId) return null
  const count = (network.bridges || []).filter(entry => entry.region_id === regionId).length + delta
  const region = props.regions.find(entry => entry.id === regionId)
  return { region: region?.name || region?.code || '', count }
}

const regionName = id => props.regions.find(region => region.id === id)?.name || ''
// "legacy_bridge_missing: cn, 0 of 2 online" / "legacy_bridge_insufficient: ...";
// a network with no bridge at all has no region.
const alertLabel = alert => (alert.region_code
  ? t(`meshAddr.legacy.alerts.${alert.code}`, { region: alert.region_code, online: alert.online, total: alert.total })
  : t('meshAddr.legacy.alerts.noBridge'))
const warningLabel = code => (te(`meshAddr.legacy.warnings.${code}`) ? t(`meshAddr.legacy.warnings.${code}`) : code)
// "none" (no encryption) is allowed only in the default mode.
const cipherOptions = computed(() => CIPHERS.map(value => ({ value, label: value, disabled: value === 'none' && Boolean(form.value?.secure_mode) })))
const nodeOptions = computed(() => {
  const taken = new Set((networks.value?.find(network => network.id === bridgeForm.value?.id)?.bridges || []).map(bridge => bridge.node_ref))
  return props.members.filter(member => !taken.has(member.node_ref))
    .map(member => ({ value: member.node_ref, label: `${member.node_name || member.node_ref} · ${member.region?.name || ''}` }))
})

const columns = computed(() => [
  { key: 'network', label: t('meshAddr.legacy.network'), primary: true },
  { key: 'mode', label: t('meshAddr.legacy.mode'), breakpoint: 'md' },
  { key: 'cidr', label: t('meshAddr.legacy.cidr'), secondary: true },
  { key: 'bridges', label: t('meshAddr.legacy.bridges'), breakpoint: 'md' },
  { key: 'state', label: t('meshAddr.legacy.state') }
])

async function load() {
  loadError.value = null
  try {
    networks.value = (await listKernelMeshLegacyNetworks()) || []
  } catch (e) {
    loadError.value = { message: meshErrorMessage(e) }
  }
}

// The first port from 11011 that no other legacy network listens on and that
// is not the region network port (11010), the transition port (11012) or the
// default responder port (11013); it is the choice of meshregion
// SuggestLegacyListenPort.
function freePort() {
  const taken = new Set([REGION_PORT, props.settings?.transition_port || 11012, props.settings?.responder_port || 11013, ...(networks.value || []).map(network => network.listen_port)])
  let port = DEFAULT_LISTEN_PORT
  while (taken.has(port) && port < 65535) port += 1
  return port
}

function openNetwork(network) {
  saveError.value = ''
  form.value = {
    id: network?.id || null,
    original: network?.name || '',
    code: network?.code || '',
    name: network?.name || '',
    secret: '',
    listen_port: network ? network.listen_port : freePort(),
    secure_mode: Boolean(network?.secure_mode),
    cipher: network?.cipher || 'aes-gcm',
    cidr: network?.cidr || '',
    subnets: (network?.subnets || []).join('\n'),
    peers: (network?.peers || []).join('\n'),
    errors: {}
  }
}

async function onMembersChanged() {
  await load()
  emit('changed')
}

function openBridge(network) {
  saveError.value = ''
  bridgeForm.value = { id: network.id, name: network.name, cidr: network.cidr, node: '', address: '', errors: {} }
}

const list = text => text.split(/[\s,]+/).filter(Boolean)

async function save() {
  const current = form.value
  if (!current || saving.value) return
  current.errors = {}
  if (!current.code.trim()) current.errors.code = t('meshAddr.common.required')
  if (!current.name) current.errors.name = t('meshAddr.common.required')
  if (!current.id && !current.secret) current.errors.secret = t('meshAddr.common.required')
  if (!current.cidr.trim()) current.errors.cidr = t('meshAddr.common.required')
  const port = Number(current.listen_port)
  if (!Number.isInteger(port) || port < 1024 || port > 65535) current.errors.listen_port = t('meshAddr.legacy.listenPortRange')
  if (Object.keys(current.errors).length) return
  saving.value = true
  saveError.value = ''
  try {
    await saveKernelMeshLegacyNetwork(current.id, {
      code: current.code,
      name: current.name,
      secret: current.secret,
      listen_port: Number(current.listen_port),
      secure_mode: current.secure_mode,
      cipher: current.cipher,
      cidr: current.cidr,
      subnets: list(current.subnets),
      peers: list(current.peers)
    })
    toast.success(t('meshAddr.common.saved'))
    form.value = null
    await load()
    emit('changed')
  } catch (e) {
    saveError.value = meshErrorText(e, t, te)
  } finally {
    saving.value = false
  }
}

async function saveBridge() {
  const current = bridgeForm.value
  if (!current || saving.value) return
  current.errors = {}
  if (!current.node) current.errors.node = t('meshAddr.common.required')
  if (!current.address.trim()) current.errors.address = t('meshAddr.common.required')
  if (Object.keys(current.errors).length) return
  // Fewer than 2 designated bridge nodes in the node's region leave it without redundancy.
  const after = designatedAfter(current.id, { nodeRef: current.node }, 1)
  if (after && after.count < MIN_BRIDGES && !(await confirm({
    title: t('meshAddr.legacy.fewBridgesTitle'),
    message: t('meshAddr.legacy.fewBridgesMessage', { region: after.region, count: after.count }),
    confirmLabel: t('meshAddr.legacy.fewBridgesConfirm'),
    tone: 'danger'
  }))) return
  saving.value = true
  saveError.value = ''
  try {
    await addKernelMeshLegacyBridge(current.id, { node: current.node, address: current.address })
    toast.success(t('meshAddr.common.saved'))
    bridgeForm.value = null
    await load()
    emit('changed')
  } catch (e) {
    saveError.value = meshErrorText(e, t, te)
  } finally {
    saving.value = false
  }
}

function removeMessage(row, bridge) {
  const after = designatedAfter(row.id, { bridge }, -1)
  const base = t('meshAddr.legacy.removeBridgeMessage')
  return after && after.count < MIN_BRIDGES ? `${base} ${t('meshAddr.legacy.fewBridgesMessage', { region: after.region, count: after.count })}` : base
}

function actions(row) {
  return [
    { key: 'edit', label: t('meshAddr.legacy.edit'), icon: Pencil, onSelect: () => openNetwork(row) },
    { key: 'bridge', label: t('meshAddr.legacy.addBridge'), icon: Link2, onSelect: () => openBridge(row) },
    { key: 'members', label: t('meshAddr.legacy.members.open'), icon: Users, onSelect: () => { membersForId.value = row.id } },
    { key: 'progress', label: t('meshAddr.legacy.progress.open'), icon: ChartNoAxesColumn, onSelect: () => { progressForId.value = row.id } },
    ...(row.bridges || []).map(bridge => ({
      key: `remove-${bridge.id}`,
      label: t('meshAddr.legacy.removeBridge', { name: bridge.node_name || bridge.node_ref }),
      icon: Unlink,
      onSelect: () => confirm({
        title: t('meshAddr.legacy.removeBridgeTitle', { name: bridge.node_name || bridge.node_ref }),
        message: removeMessage(row, bridge),
        confirmLabel: t('meshAddr.legacy.removeConfirm'),
        tone: 'danger',
        onConfirm: async () => {
          try {
            await removeKernelMeshLegacyBridge(row.id, bridge.id)
          } catch (e) {
            throw new Error(meshErrorText(e, t, te))
          }
          toast.success(t('meshAddr.common.deleted'))
          await load()
          emit('changed')
        }
      })
    })),
    {
      key: 'delete',
      label: row.can_delete === false ? t('meshAddr.legacy.deleteBlocked') : t('meshAddr.common.delete'),
      icon: Trash2,
      danger: true,
      // Only a decommissioned network, or one that was never delivered.
      disabled: row.can_delete === false,
      separatorBefore: true,
      onSelect: () => confirm({
        title: t('meshAddr.legacy.deleteTitle', { name: row.name }),
        message: t('meshAddr.legacy.deleteMessage'),
        confirmLabel: t('meshAddr.common.deleteConfirm'),
        tone: 'danger',
        onConfirm: async () => {
          try {
            await deleteKernelMeshLegacyNetwork(row.id)
          } catch (e) {
            throw new Error(meshErrorText(e, t, te))
          }
          toast.success(t('meshAddr.common.deleted'))
          await load()
          emit('changed')
        }
      })
    }
  ]
}

onMounted(load)
</script>

<style scoped src="./meshAddr.css"></style>
