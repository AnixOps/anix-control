<template>
  <UiSheet :open="Boolean(network)" size="lg" :title="t('meshAddr.legacy.members.title', { name: network?.name || '' })" @update:open="value => { if (!value) emit('close') }">
    <div v-if="network" class="mesh-form" data-testid="mesh-legacy-members">
      <p class="mesh-muted">{{ t('meshAddr.legacy.members.description') }}</p>
      <p v-if="locked" class="mesh-error" role="alert" data-testid="mesh-legacy-members-locked">{{ t('meshAddr.legacy.members.decommissioning', { state: t(`meshAddr.legacy.members.decommissionStates.${network.decommission_state}`) }) }}</p>
      <div class="mesh-toolbar">
        <span class="mesh-muted">{{ t('meshAddr.legacy.members.selected', { count: selected.length }) }}</span>
        <UiButton variant="secondary" :icon="LogOut" :disabled="!selected.length || busy" data-testid="mesh-legacy-members-migrate" @click="migrateOut">{{ t('meshAddr.legacy.members.migrateOut') }}</UiButton>
      </div>
      <UiDataTable
        :columns="columns"
        :rows="items || []"
        row-key="id"
        :label="t('meshAddr.legacy.members.title', { name: network.name })"
        :row-label="row => row.node_name || row.node_ref"
        :loading="!items && !loadError"
        :error="items ? null : loadError"
        :error-title="t('meshAddr.legacy.members.loadFailed')"
        :empty-title="t('meshAddr.legacy.members.empty')"
        data-testid="mesh-legacy-members-table"
        @retry="load"
      >
        <template #cell-select="{ row }">
          <UiCheckbox
            :model-value="selected.includes(row.node_ref)"
            :disabled="!canMigrate(row)"
            :aria-label="t('meshAddr.legacy.members.select', { name: row.node_name || row.node_ref })"
            :data-testid="`mesh-legacy-member-select-${row.node_ref}`"
            @update:model-value="checked => toggle(row.node_ref, checked)"
          />
        </template>
        <template #cell-node="{ row }">
          <span class="mesh-cell">
            <span>{{ row.node_name || row.node_ref }}</span>
            <span class="mesh-muted mesh-mono">{{ row.node_ref }} · {{ row.address }}</span>
            <span v-if="otherPlatform(row.platform)" class="mesh-muted">{{ t('meshAddr.legacy.members.platformHint', { platform: row.platform }) }}</span>
          </span>
        </template>
        <template #cell-state="{ row }">
          <span class="mesh-cell">
            <UiBadge :tone="stateTone(row)" :label="stateLabel(row)" :data-testid="`mesh-legacy-member-state-${row.node_ref}`" />
            <span v-if="row.phase === 'replacing'" class="mesh-muted">{{ t('meshAddr.legacy.members.replacing') }}</span>
            <span v-if="replaceReason(row)" class="mesh-error" data-testid="mesh-legacy-member-reason">{{ replaceReason(row) }}</span>
            <UiButton v-if="canCancelReplace(row)" size="sm" :disabled="busy" :data-testid="`mesh-legacy-member-cancel-replace-${row.node_ref}`" @click="cancelReplace(row)">{{ t('meshAddr.legacy.members.cancelReplace') }}</UiButton>
          </span>
        </template>
        <template #cell-added="{ row }">
          <span class="mesh-muted">{{ row.added_at ? format.dateTime(row.added_at) : '' }}</span>
        </template>
      </UiDataTable>

      <form v-if="!locked" class="mesh-form" novalidate data-testid="mesh-legacy-members-add-form" @submit.prevent="addOne">
        <h3 class="mesh-subtitle">{{ t('meshAddr.legacy.members.addTitle') }}</h3>
        <UiSelect v-model="node" size="md" :label="t('meshAddr.legacy.members.node')" :help="t('meshAddr.legacy.members.nodeHelp')" :options="nodeOptions" :error="errors.node" data-testid="mesh-legacy-members-node" />
        <p v-if="chosenPlatformHint" class="mesh-muted">{{ chosenPlatformHint }}</p>
        <UiTextField v-model="address" size="md" :label="t('meshAddr.legacy.members.address')" :help="t('meshAddr.legacy.members.addressHelp', { cidr: network.cidr })" :error="errors.address" data-testid="mesh-legacy-members-address" />
        <div>
          <UiButton type="submit" variant="primary" :icon="Plus" :loading="busy" :disabled="busy" data-testid="mesh-legacy-members-add">{{ t('meshAddr.legacy.members.add') }}</UiButton>
        </div>
      </form>

      <form v-if="!locked" class="mesh-form" novalidate data-testid="mesh-legacy-members-batch-form" @submit.prevent="addBatch">
        <h3 class="mesh-subtitle">{{ t('meshAddr.legacy.members.batchTitle') }}</h3>
        <UiTextarea v-model="batch" :rows="4" :label="t('meshAddr.legacy.members.batch')" :help="t('meshAddr.legacy.members.batchHelp')" :error="errors.batch" placeholder="proxy-5 10.126.0.21" data-testid="mesh-legacy-members-batch" />
        <div>
          <UiButton type="submit" :icon="Plus" :loading="busy" :disabled="busy" data-testid="mesh-legacy-members-batch-add">{{ t('meshAddr.legacy.members.batchAdd') }}</UiButton>
        </div>
      </form>

      <form v-if="!locked" class="mesh-form" novalidate data-testid="mesh-legacy-members-replace-form" @submit.prevent="replaceStart">
        <h3 class="mesh-subtitle">{{ t('meshAddr.legacy.members.replaceTitle') }}</h3>
        <p class="mesh-muted">{{ t('meshAddr.legacy.members.replaceHelp') }}</p>
        <UiSelect v-model="replaceNode" size="md" :label="t('meshAddr.legacy.members.replaceNode')" :options="replaceOptions" :error="errors.replaceNode" data-testid="mesh-legacy-members-replace-node" />
        <UiTextField v-model="replaceAddress" size="md" :label="t('meshAddr.legacy.members.replaceAddress')" :help="t('meshAddr.legacy.members.replaceAddressHelp')" data-testid="mesh-legacy-members-replace-address" />
        <div>
          <UiButton type="submit" variant="secondary" :icon="LogOut" :disabled="busy" data-testid="mesh-legacy-members-replace">{{ t('meshAddr.legacy.members.replaceStart') }}</UiButton>
        </div>
      </form>
      <p v-if="error" class="mesh-error" role="alert">{{ error }}</p>
    </div>
  </UiSheet>
</template>

<script setup>
// 组网 → 旧网络 → 下发成员: the nodes that get a legacy network without
// bridging it (spec section 15.11.3). They are added one by one or in a batch,
// with their address in the legacy network; they leave only by migrating out,
// which asks first because the node leaves the network.
import { computed, ref, watch } from 'vue'
import { LogOut, Plus } from '@lucide/vue'
import { UiBadge, UiButton, UiCheckbox, UiDataTable, UiSelect, UiSheet, UiTextarea, UiTextField, useConfirm, useFormat, useToast } from '@/ui'
import { useAppI18n } from '@/composables/useAppI18n'
import { addKernelMeshLegacyMembers, cancelReplaceKernelMeshLegacyMembers, listKernelMeshLegacyMembers, migrateOutKernelMeshLegacyMembers } from '@/api/kernel'
import { meshErrorMessage, meshErrorText, parseLegacyMemberLines } from '../meshModel'

const props = defineProps({
  // The legacy network (a row of the list) whose delivery set is shown; null closes the sheet.
  network: { type: Object, default: null },
  // The nodes in the mesh: home memberships with node_ref, node_name, region and status.
  members: { type: Array, default: () => [] }
})
const emit = defineEmits(['close', 'changed'])
const { t, te } = useAppI18n()
const toast = useToast()
const confirm = useConfirm()
const format = useFormat()

const items = ref(null)
const loadError = ref(null)
const selected = ref([])
const node = ref('')
const address = ref('')
const batch = ref('')
// A node that is no member yet and keeps a local network of the name (the replace path).
const replaceNode = ref('')
const replaceAddress = ref('')
const errors = ref({})
const error = ref('')
const busy = ref(false)

// A network that is being decommissioned or is takes no member and no migration out.
const locked = computed(() => Boolean(props.network?.decommission_state))

const columns = computed(() => [
  { key: 'select', label: t('meshAddr.legacy.members.selectColumn') },
  { key: 'node', label: t('meshAddr.legacy.members.nodeColumn'), primary: true },
  { key: 'state', label: t('meshAddr.legacy.members.state') },
  { key: 'added', label: t('meshAddr.legacy.members.added'), breakpoint: 'md' }
])

// A node can be added unless it already is in this delivery set (migrated ones
// may return) or bridges this network.
const nodeOptions = computed(() => {
  const taken = new Set((items.value || []).filter(row => row.state !== 'migrated').map(row => row.node_ref))
  for (const bridge of props.network?.bridges || []) taken.add(bridge.node_ref)
  return props.members.filter(member => !taken.has(member.node_ref))
    .map(member => ({ value: member.node_ref, label: `${member.node_name || member.node_ref} · ${member.region?.name || ''}` }))
})

// Every node of the mesh that is not in this delivery set and does not bridge the
// network may start the replace path.
const replaceOptions = computed(() => nodeOptions.value)

const platformOfNode = nodeRef => String(props.members.find(member => member.node_ref === nodeRef)?.status?.platform || '').toLowerCase()
const otherPlatform = platform => Boolean(platform) && platform !== 'linux'
const chosenPlatformHint = computed(() => {
  const platform = platformOfNode(node.value)
  return otherPlatform(platform) ? t('meshAddr.legacy.members.platformHint', { platform }) : ''
})

const stateLabel = row => t(`meshAddr.legacy.members.states.${row.state}`)
const stateTone = row => ({ active: 'success', migrating_out: 'warning' }[row.state] || 'neutral')
// Only a member that is active can be migrated out; one already migrating out
// or migrated is left as it is.
const canMigrate = row => row.state === 'active'

function toggle(nodeRef, checked) {
  selected.value = checked ? [...new Set([...selected.value, nodeRef])] : selected.value.filter(entry => entry !== nodeRef)
}

async function load() {
  if (!props.network) return
  loadError.value = null
  try {
    items.value = (await listKernelMeshLegacyMembers(props.network.id)) || []
    selected.value = selected.value.filter(nodeRef => items.value.some(row => row.node_ref === nodeRef && canMigrate(row)))
  } catch (e) {
    loadError.value = { message: meshErrorMessage(e) }
  }
}

watch(() => props.network?.id, id => {
  items.value = null
  selected.value = []
  node.value = ''
  address.value = ''
  batch.value = ''
  replaceNode.value = ''
  replaceAddress.value = ''
  errors.value = {}
  error.value = ''
  if (id) load()
}, { immediate: true })

async function add(entries) {
  busy.value = true
  error.value = ''
  try {
    await addKernelMeshLegacyMembers(props.network.id, entries)
    toast.success(t('meshAddr.common.saved'))
    await load()
    emit('changed')
    return true
  } catch (e) {
    error.value = meshErrorText(e, t, te)
    return false
  } finally {
    busy.value = false
  }
}

async function addOne() {
  if (busy.value) return
  errors.value = {}
  if (!node.value) errors.value.node = t('meshAddr.common.required')
  if (!address.value.trim()) errors.value.address = t('meshAddr.common.required')
  if (Object.keys(errors.value).length) return
  if (await add([{ node_ref: node.value, address: address.value }])) {
    node.value = ''
    address.value = ''
  }
}

async function addBatch() {
  if (busy.value) return
  errors.value = {}
  const entries = parseLegacyMemberLines(batch.value)
  if (!entries || !entries.length) {
    errors.value.batch = t('meshAddr.legacy.members.batchInvalid')
    return
  }
  if (await add(entries)) batch.value = ''
}

// Asks first, because the node leaves the network, then migrates refs out
// (address only for the replace path of one node).
async function confirmMigrateOut(refs, address = '') {
  const names = refs.map(nodeRef => items.value?.find(row => row.node_ref === nodeRef)?.node_name
    || props.members.find(member => member.node_ref === nodeRef)?.node_name || nodeRef).join(', ')
  await confirm({
    title: t('meshAddr.legacy.members.migrateTitle', { count: refs.length }),
    message: t('meshAddr.legacy.members.migrateMessage', { name: props.network.name, nodes: names }),
    confirmLabel: t('meshAddr.legacy.members.migrateConfirm'),
    tone: 'danger',
    onConfirm: async () => {
      busy.value = true
      try {
        await (address ? migrateOutKernelMeshLegacyMembers(props.network.id, refs, address) : migrateOutKernelMeshLegacyMembers(props.network.id, refs))
      } catch (e) {
        throw new Error(meshErrorText(e, t, te))
      } finally {
        busy.value = false
      }
      toast.success(t('meshAddr.legacy.members.migrateRequested'))
      selected.value = []
      replaceNode.value = ''
      replaceAddress.value = ''
      await load()
      emit('changed')
    }
  })
}

async function migrateOut() {
  if (busy.value || !selected.value.length) return
  await confirmMigrateOut([...selected.value])
}

async function replaceStart() {
  if (busy.value) return
  errors.value = {}
  if (!replaceNode.value) {
    errors.value.replaceNode = t('meshAddr.common.required')
    return
  }
  await confirmMigrateOut([replaceNode.value], replaceAddress.value.trim())
}

// Why the Agent does not end a replacement: the reason of its alert on the panel item.
const replaceReason = row => (row.phase === 'replacing' && row.unmanaged_reason && te(`meshAddr.legacy.members.replaceReasons.${row.unmanaged_reason}`) ? t(`meshAddr.legacy.members.replaceReasons.${row.unmanaged_reason}`) : '')

// Only a member that is migrating out in the replacing phase can be taken back;
// the item is delivered the whole time, so nothing is withdrawn.
const canCancelReplace = row => !locked.value && row.state === 'migrating_out' && row.phase === 'replacing'

async function cancelReplace(row) {
  if (busy.value) return
  await confirm({
    title: t('meshAddr.legacy.members.cancelReplaceTitle', { name: row.node_name || row.node_ref }),
    message: t('meshAddr.legacy.members.cancelReplaceMessage'),
    confirmLabel: t('meshAddr.legacy.members.cancelReplaceConfirm'),
    onConfirm: async () => {
      busy.value = true
      try {
        await cancelReplaceKernelMeshLegacyMembers(props.network.id, [row.node_ref])
      } catch (e) {
        throw new Error(meshErrorText(e, t, te))
      } finally {
        busy.value = false
      }
      toast.success(t('meshAddr.legacy.members.cancelReplaceDone'))
      await load()
      emit('changed')
    }
  })
}
</script>

<style scoped src="./meshAddr.css"></style>
