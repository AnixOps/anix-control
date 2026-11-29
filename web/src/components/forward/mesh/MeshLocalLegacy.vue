<template>
  <UiSection :title="t('meshAddr.localLegacy.title')" :description="t('meshAddr.localLegacy.description')" heading-tag="h2" data-testid="mesh-local-legacy-section">
    <form class="mesh-form" novalidate @submit.prevent="add">
      <UiSelect v-model="node" size="md" :label="t('meshAddr.localLegacy.node')" :options="nodeOptions" data-testid="mesh-local-legacy-node" />
      <UiTextField v-model="name" size="md" :label="t('meshAddr.localLegacy.name')" :help="t('meshAddr.localLegacy.nameHelp')" :error="nameError" data-testid="mesh-local-legacy-name" />
      <p v-if="error" class="mesh-error" role="alert">{{ error }}</p>
      <div>
        <UiButton type="submit" variant="primary" :icon="Plus" :loading="saving" :disabled="saving || !node" data-testid="mesh-local-legacy-add">{{ t('meshAddr.localLegacy.add') }}</UiButton>
      </div>
    </form>
    <p v-if="node && !items.length" class="mesh-muted">{{ t('meshAddr.localLegacy.empty') }}</p>
    <ul v-if="items.length" class="mesh-cell" data-testid="mesh-local-legacy-list">
      <li v-for="item in items" :key="item.id">
        <span>{{ item.name }}</span>
        <UiButton variant="ghost" size="sm" :icon="Trash2" :aria-label="t('meshAddr.localLegacy.remove', { name: item.name })" @click="remove(item)" />
      </li>
    </ul>
  </UiSection>
</template>

<script setup>
// 组网 → 旧网络: register the name of a legacy network a node already runs
// from its own installer. A node with a registration whose name is not yet
// entered as a legacy network is sent no mesh configuration.
import { computed, ref, watch } from 'vue'
import { Plus, Trash2 } from '@lucide/vue'
import { UiButton, UiSection, UiSelect, UiTextField, useConfirm, useToast } from '@/ui'
import { useAppI18n } from '@/composables/useAppI18n'
import { addKernelMeshLocalLegacy, listKernelMeshLocalLegacy, removeKernelMeshLocalLegacy } from '@/api/kernel'
import { meshErrorMessage } from '../meshModel'

const props = defineProps({
  members: { type: Array, default: () => [] }
})
const emit = defineEmits(['changed'])
const { t } = useAppI18n()
const toast = useToast()
const confirm = useConfirm()

const node = ref('')
const name = ref('')
const nameError = ref('')
const error = ref('')
const saving = ref(false)
const items = ref([])

const nodeOptions = computed(() => props.members.map(member => ({ value: member.node_ref, label: member.node_name || member.node_ref })))

async function load() {
  items.value = []
  if (!node.value) return
  try {
    const answer = await listKernelMeshLocalLegacy(node.value)
    items.value = Array.isArray(answer) ? answer : (answer?.items || [])
  } catch (e) {
    error.value = meshErrorMessage(e)
  }
}
watch(node, load)

// The name is 1 to 64 bytes with no control characters, stored as typed.
function problem(value) {
  if (!value) return 'required'
  if (new TextEncoder().encode(value).length > 64) return 'length'
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(value)) return 'control'
  return ''
}

async function add() {
  if (saving.value || !node.value) return
  const found = problem(name.value)
  nameError.value = found ? t(`meshAddr.localLegacy.problems.${found}`) : ''
  if (found) return
  saving.value = true
  error.value = ''
  try {
    await addKernelMeshLocalLegacy(node.value, name.value)
    name.value = ''
    toast.success(t('meshAddr.common.saved'))
    await load()
    emit('changed')
  } catch (e) {
    error.value = meshErrorMessage(e)
  } finally {
    saving.value = false
  }
}

async function remove(item) {
  if (!(await confirm({ title: t('meshAddr.localLegacy.removeTitle'), message: t('meshAddr.localLegacy.removeMessage', { name: item.name }), tone: 'danger' }))) return
  try {
    await removeKernelMeshLocalLegacy(node.value, item.id)
    await load()
    emit('changed')
  } catch (e) {
    error.value = meshErrorMessage(e)
  }
}
</script>

<style scoped src="./meshAddr.css"></style>
