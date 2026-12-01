<template>
  <UiSheet :open="Boolean(network)" size="lg" :title="t('meshAddr.legacy.progress.title', { name: network?.name || '' })" @update:open="value => { if (!value) emit('close') }">
    <div v-if="network" class="mesh-form" data-testid="mesh-legacy-progress">
      <p v-if="loadError" class="mesh-error" role="alert">{{ t('meshAddr.legacy.progress.loadFailed') }}: {{ loadError }}</p>
      <template v-if="progress">
        <dl class="mesh-stats" data-testid="mesh-legacy-progress-figures">
          <div><dt>{{ t('meshAddr.legacy.progress.migrated') }}</dt><dd data-testid="mesh-legacy-progress-migrated">{{ progress.migrated }}</dd></div>
          <div><dt>{{ t('meshAddr.legacy.progress.stillOnline') }}</dt><dd data-testid="mesh-legacy-progress-online">{{ progress.still.online }}</dd></div>
          <div><dt>{{ t('meshAddr.legacy.progress.stillOffline') }}</dt><dd data-testid="mesh-legacy-progress-offline">{{ progress.still.offline }}</dd></div>
          <div><dt>{{ t('meshAddr.legacy.progress.total') }}</dt><dd data-testid="mesh-legacy-progress-total">{{ progress.total }}</dd></div>
          <div><dt>{{ t('meshAddr.legacy.progress.bridges') }}</dt><dd data-testid="mesh-legacy-progress-bridges">{{ progress.bridges }}</dd></div>
        </dl>
        <p v-if="progress.local_unlisted > 0" class="mesh-muted" data-testid="mesh-legacy-progress-unlisted">{{ t('meshAddr.legacy.progress.localUnlisted', { count: progress.local_unlisted }) }}</p>
        <p v-if="progress.incomplete" class="mesh-error" role="alert" data-testid="mesh-legacy-progress-incomplete">{{ t('meshAddr.legacy.progress.incomplete') }}</p>
        <h3 class="mesh-subtitle">{{ t('meshAddr.legacy.progress.itemsTitle') }}</h3>
        <UiDataTable
          :columns="itemColumns"
          :rows="progress.still.items || []"
          row-key="address"
          :label="t('meshAddr.legacy.progress.itemsTitle')"
          :row-label="row => row.address"
          :empty-title="t('meshAddr.legacy.progress.itemsEmpty')"
          data-testid="mesh-legacy-progress-table"
        >
          <template #cell-address="{ row }"><span class="mesh-mono">{{ row.address }}</span></template>
          <template #cell-node="{ row }">{{ row.node_name || row.node_ref || t('meshAddr.legacy.progress.previousNode') }}</template>
          <template #cell-last="{ row }"><span class="mesh-muted">{{ row.last_seen_at ? format.dateTime(row.last_seen_at) : t('meshAddr.legacy.progress.neverSeen') }}</span></template>
          <template #cell-state="{ row }">
            <span class="mesh-badges">
              <UiBadge :tone="row.online ? 'success' : 'neutral'" :label="row.online ? t('meshAddr.legacy.progress.online') : t('meshAddr.legacy.progress.offline')" />
              <UiBadge v-if="row.migrating_out" tone="warning" :label="t('meshAddr.legacy.progress.migratingOut')" data-testid="mesh-legacy-progress-migrating" />
              <UiBadge v-if="row.local" tone="warning" :label="t('meshAddr.legacy.progress.local')" data-testid="mesh-legacy-progress-local" />
            </span>
          </template>
        </UiDataTable>
      </template>

      <section v-if="decommission" class="mesh-form" data-testid="mesh-legacy-decommission">
        <h3 class="mesh-subtitle">{{ t('meshAddr.legacy.decommission.title') }}</h3>
        <template v-if="decommission.decommission_state === ''">
          <p class="mesh-muted">{{ t('meshAddr.legacy.decommission.description') }}</p>
          <ul class="mesh-conditions" data-testid="mesh-legacy-decommission-conditions">
            <li v-for="condition in decommission.conditions || []" :key="condition.code" :data-testid="`mesh-legacy-condition-${condition.code}`">
              <UiBadge :tone="condition.met ? 'success' : 'warning'" :label="condition.met ? t('meshAddr.legacy.decommission.met') : t('meshAddr.legacy.decommission.unmet')" />
              {{ conditionLabel(condition.code) }}
            </li>
          </ul>
          <p class="mesh-muted" data-testid="mesh-legacy-decommission-since">{{ sinceText }}</p>
          <p data-testid="mesh-legacy-decommission-ready">{{ decommission.ready ? t('meshAddr.legacy.decommission.ready') : t('meshAddr.legacy.decommission.notReady') }}</p>
          <div>
            <UiButton variant="danger" :icon="PowerOff" :disabled="!decommission.ready || busy" data-testid="mesh-legacy-decommission-start" @click="startDecommission">{{ t('meshAddr.legacy.decommission.action') }}</UiButton>
          </div>
        </template>
        <template v-else-if="decommission.decommission_state === 'withdrawing'">
          <p data-testid="mesh-legacy-decommission-withdrawing">{{ t('meshAddr.legacy.decommission.withdrawing') }}</p>
          <h4 class="mesh-subtitle">{{ t('meshAddr.legacy.decommission.pending') }}</h4>
          <p v-if="!(decommission.pending_nodes || []).length" class="mesh-muted">{{ t('meshAddr.legacy.decommission.pendingEmpty') }}</p>
          <ul v-else class="mesh-conditions" data-testid="mesh-legacy-decommission-pending">
            <li v-for="node in decommission.pending_nodes" :key="node.node_ref">
              <UiCheckbox
                :model-value="dropSelected.includes(node.node_ref)"
                :aria-label="t('meshAddr.legacy.decommission.selectNode', { name: node.node_name || node.node_ref })"
                :data-testid="`mesh-legacy-pending-select-${node.node_ref}`"
                @update:model-value="checked => toggleDrop(node.node_ref, checked)"
              />
              {{ node.node_name || node.node_ref }} <span class="mesh-muted mesh-mono">{{ node.node_ref }} · {{ t(`meshAddr.legacy.decommission.role.${node.role}`) }}</span>
              <UiButton size="sm" :disabled="busy" :data-testid="`mesh-legacy-pending-drop-${node.node_ref}`" @click="dropNodes([node])">{{ t('meshAddr.legacy.decommission.drop') }}</UiButton>
            </li>
          </ul>
          <div v-if="(decommission.pending_nodes || []).length">
            <UiButton :disabled="!dropSelected.length || busy" data-testid="mesh-legacy-pending-drop-selected" @click="dropNodes(selectedPending)">{{ t('meshAddr.legacy.decommission.dropSelected', { count: dropSelected.length }) }}</UiButton>
          </div>
          <div>
            <UiButton :icon="Undo2" :disabled="busy" data-testid="mesh-legacy-decommission-cancel" @click="cancelDecommission">{{ t('meshAddr.legacy.decommission.cancel') }}</UiButton>
          </div>
        </template>
        <p v-else data-testid="mesh-legacy-decommission-done">{{ t('meshAddr.legacy.decommission.done', { time: decommission.key_deleted_at ? format.dateTime(decommission.key_deleted_at) : '' }) }}</p>
        <template v-if="(decommission.offline_nodes || []).length">
          <h4 class="mesh-subtitle">{{ t('meshAddr.legacy.decommission.offlineTitle') }}</h4>
          <ul class="mesh-conditions" data-testid="mesh-legacy-decommission-offline">
            <li v-for="node in decommission.offline_nodes" :key="node.node_ref">{{ node.node_name || node.node_ref }} <span class="mesh-muted mesh-mono">{{ node.node_ref }} · {{ t(`meshAddr.legacy.decommission.role.${node.role}`) }}</span></li>
          </ul>
        </template>
      </section>
      <p v-if="error" class="mesh-error" role="alert">{{ error }}</p>
    </div>
  </UiSheet>
</template>

<script setup>
// 组网 → 旧网络 → 迁移进度与下线 (spec section 15.11.3 items 4 and 5): the
// progress the panel counts from the Agents' reports, and the decommissioning
// that is offered once its conditions have held for 24 hours. The panel only
// shows it; confirming is the administrator's, and says what follows.
import { computed, ref, watch } from 'vue'
import { PowerOff, Undo2 } from '@lucide/vue'
import { UiBadge, UiButton, UiCheckbox, UiDataTable, UiSheet, useConfirm, useFormat, useToast } from '@/ui'
import { useAppI18n } from '@/composables/useAppI18n'
import { cancelKernelMeshLegacyDecommission, decommissionKernelMeshLegacyNetwork, dropKernelMeshLegacyDecommissionNodes, getKernelMeshLegacyDecommission, getKernelMeshLegacyProgress } from '@/api/kernel'
import { meshErrorMessage, meshErrorText } from '../meshModel'

const props = defineProps({
  // The legacy network (a row of the list); null closes the sheet.
  network: { type: Object, default: null }
})
const emit = defineEmits(['close', 'changed'])
const { t, te } = useAppI18n()
const toast = useToast()
const confirm = useConfirm()
const format = useFormat()

const progress = ref(null)
const decommission = ref(null)
const loadError = ref('')
const error = ref('')
const busy = ref(false)
// The pending nodes ticked to stop waiting for.
const dropSelected = ref([])

const itemColumns = computed(() => [
  { key: 'address', label: t('meshAddr.legacy.progress.address'), primary: true },
  { key: 'node', label: t('meshAddr.legacy.progress.node') },
  { key: 'last', label: t('meshAddr.legacy.progress.lastSeen'), breakpoint: 'md' },
  { key: 'state', label: t('meshAddr.legacy.progress.state') }
])

const conditionLabel = code => (te(`meshAddr.legacy.decommission.conditions.${code}`) ? t(`meshAddr.legacy.decommission.conditions.${code}`) : code)

const sinceText = computed(() => {
  const since = decommission.value?.ready_since
  if (!since) return t('meshAddr.legacy.decommission.notSince')
  const hours = Math.min(24, Math.max(0, (Date.now() - Date.parse(since)) / 3600000))
  return t('meshAddr.legacy.decommission.since', { time: format.dateTime(since), hours: (Math.floor(hours * 10) / 10).toFixed(1) })
})

async function load() {
  if (!props.network) return
  loadError.value = ''
  try {
    const [counted, state] = await Promise.all([getKernelMeshLegacyProgress(props.network.id), getKernelMeshLegacyDecommission(props.network.id)])
    progress.value = counted
    decommission.value = state
    const pending = (state?.pending_nodes || []).map(node => node.node_ref)
    dropSelected.value = dropSelected.value.filter(ref => pending.includes(ref))
  } catch (e) {
    loadError.value = meshErrorMessage(e)
  }
}

watch(() => props.network?.id, id => {
  progress.value = null
  decommission.value = null
  loadError.value = ''
  error.value = ''
  dropSelected.value = []
  if (id) load()
}, { immediate: true })

const listText = (rows, describe) => {
  const shown = rows.slice(0, 20).map(describe)
  if (rows.length > shown.length) shown.push(`+${rows.length - shown.length}`)
  return shown.length ? shown.join(', ') : t('meshAddr.legacy.decommission.none')
}

async function startDecommission() {
  if (busy.value || !decommission.value?.ready) return
  const name = props.network.name
  await confirm({
    title: t('meshAddr.legacy.decommission.confirmTitle', { name }),
    message: t('meshAddr.legacy.decommission.confirmMessage', {
      name,
      members: listText(decommission.value.recent_members || [], row => `${row.address}${row.node_name ? ` (${row.node_name})` : ''}`),
      offline: listText(decommission.value.offline_nodes || [], node => node.node_name || node.node_ref)
    }),
    confirmLabel: t('meshAddr.legacy.decommission.confirmLabel'),
    tone: 'danger',
    onConfirm: async () => {
      busy.value = true
      try {
        await decommissionKernelMeshLegacyNetwork(props.network.id)
      } catch (e) {
        throw new Error(meshErrorText(e, t, te))
      } finally {
        busy.value = false
      }
      toast.success(t('meshAddr.legacy.decommission.requested'))
      await load()
      emit('changed')
    }
  })
}

const selectedPending = computed(() => (decommission.value?.pending_nodes || []).filter(node => dropSelected.value.includes(node.node_ref)))

const toggleDrop = (ref, checked) => {
  dropSelected.value = checked ? [...new Set([...dropSelected.value, ref])] : dropSelected.value.filter(item => item !== ref)
}

// The panel stops waiting for the nodes: if no node is left pending the key is
// deleted and the network cannot be restored, so the dialog says so.
async function dropNodes(nodes) {
  if (busy.value || !nodes.length) return
  const refs = nodes.map(node => node.node_ref)
  await confirm({
    title: t('meshAddr.legacy.decommission.dropTitle', { count: refs.length }),
    message: t('meshAddr.legacy.decommission.dropMessage', { nodes: nodes.map(node => node.node_name || node.node_ref).join(', ') }),
    confirmLabel: t('meshAddr.legacy.decommission.dropConfirm'),
    tone: 'danger',
    onConfirm: async () => {
      busy.value = true
      try {
        await dropKernelMeshLegacyDecommissionNodes(props.network.id, refs)
      } catch (e) {
        // A node that is not pending any more, or a decommissioning that is done: show the real state.
        await load()
        const code = e?.response?.data?.error?.code
        throw new Error(code === 'mesh_conflict' ? t('meshAddr.legacy.decommission.dropConflict', { message: meshErrorMessage(e) }) : meshErrorText(e, t, te))
      } finally {
        busy.value = false
      }
      toast.success(t('meshAddr.legacy.decommission.dropped'))
      await load()
      emit('changed')
    }
  })
}

async function cancelDecommission() {
  if (busy.value) return
  await confirm({
    title: t('meshAddr.legacy.decommission.cancelTitle', { name: props.network.name }),
    message: t('meshAddr.legacy.decommission.cancelMessage'),
    confirmLabel: t('meshAddr.legacy.decommission.cancelConfirm'),
    onConfirm: async () => {
      busy.value = true
      try {
        await cancelKernelMeshLegacyDecommission(props.network.id)
      } catch (e) {
        throw new Error(meshErrorText(e, t, te))
      } finally {
        busy.value = false
      }
      toast.success(t('meshAddr.legacy.decommission.cancelled'))
      await load()
      emit('changed')
    }
  })
}
</script>

<style scoped src="./meshAddr.css"></style>
