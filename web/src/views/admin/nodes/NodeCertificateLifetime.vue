<template>
  <UiGroupedList :title="t('admin.nodes.certLifetime.title')" data-testid="node-cert-lifetime">
    <UiGroupedListRow
      v-if="certificate.notAfter"
      :label="t('admin.nodes.certLifetime.notAfter')"
      :value="format.dateTime(certificate.notAfter)"
      data-testid="node-cert-lifetime-not-after"
    />
    <UiGroupedListRow
      :label="t('admin.nodes.certLifetime.label')"
      :description="t('admin.nodes.certLifetime.help')"
      label-for="node-cert-lifetime-days"
    >
      <span class="node-cert-lifetime__control">
        <UiNumberField
          id="node-cert-lifetime-days"
          v-model="days"
          :unit="t('admin.nodes.certLifetime.unit')"
          :min="MIN_DAYS"
          :max="MAX_DAYS"
          :disabled="saving"
          size="md"
        />
        <UiButton :loading="saving" :disabled="!valid" data-testid="node-cert-lifetime-save" @click="save">{{ t('admin.nodes.certLifetime.save') }}</UiButton>
      </span>
    </UiGroupedListRow>
  </UiGroupedList>
</template>

<script setup>
// 证书有效期 in the node page's 凭据 tab: the lifetime of the node's next Agent
// mTLS certificate, 7 to 90 days (default 7), for machines that stay offline
// for long periods. It applies from the node's next renewal; the certificate
// it holds keeps its end. PUT /api/v4/kernel/agents/certificate-lifetime
import { computed, onMounted, ref, watch } from 'vue'
import { setKernelAgentCertificateLifetime } from '@/api/kernel'
import { useAppI18n } from '@/composables/useAppI18n'
import { UiButton, UiNumberField, useToast } from '@/ui'
import { useFormat } from '@/ui/composables/useFormat'
import UiGroupedList from '@/ui/UiGroupedList.vue'
import UiGroupedListRow from '@/ui/UiGroupedListRow.vue'
import { certificateOf, nodeRef } from './agentConnection'
import { readKernelError } from './nodeGroupData'
import { useNodeTransports } from './useNodeTransports'

const MIN_DAYS = 7
const MAX_DAYS = 90

const props = defineProps({
  nodeId: { type: [Number, String], required: true }
})
const { t } = useAppI18n()
const format = useFormat()
const toast = useToast()
const { entries, load } = useNodeTransports()

const entry = computed(() => entries.value.get(nodeRef(props.nodeId)) || null)
const certificate = computed(() => certificateOf(entry.value))
const days = ref(MIN_DAYS)
const saving = ref(false)
const valid = computed(() => Number.isInteger(days.value) && days.value >= MIN_DAYS && days.value <= MAX_DAYS)

watch(entry, value => { days.value = value?.certificate_lifetime_days || MIN_DAYS })
onMounted(() => load([props.nodeId]))

async function save() {
  if (!valid.value || saving.value) return
  saving.value = true
  try {
    await setKernelAgentCertificateLifetime({ node: nodeRef(props.nodeId), days: days.value })
    toast.success(t('admin.nodes.certLifetime.saved'))
  } catch (error) {
    toast.error(t('admin.nodes.certLifetime.failed', { message: readKernelError(error).message }))
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.node-cert-lifetime__control {
  display: inline-flex;
  gap: var(--space-2);
  align-items: center;
}
</style>
