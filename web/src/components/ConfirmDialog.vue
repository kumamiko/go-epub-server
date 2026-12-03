<script setup lang="ts">
import AppButton from './AppButton.vue'
import AppModal from './AppModal.vue'

/** 统一确认框：单个删除、批量删除、以及后续所有「二次确认」都用它 */
withDefaults(
  defineProps<{
    open: boolean
    title: string
    confirmText?: string
    cancelText?: string
    danger?: boolean
    loading?: boolean
  }>(),
  { confirmText: '确认', cancelText: '取消', danger: false, loading: false },
)
const emit = defineEmits<{ 'update:open': [boolean]; confirm: [] }>()
</script>

<template>
  <AppModal :open="open" width="max-w-[430px]" @update:open="emit('update:open', $event)">
    <div class="sheet-head">
      <h3 class="sheet-title">{{ title }}</h3>
      <button
        type="button"
        class="ctl ctl-ghost ctl-sm ctl-square -mt-1 -mr-1"
        aria-label="关闭"
        @click="emit('update:open', false)"
      >
        <UIcon name="i-lucide-x" class="size-3.5" />
      </button>
    </div>
    <div class="sheet-body">
      <p class="text-[13px] leading-[1.75] text-[var(--app-muted)]">
        <slot />
      </p>
    </div>
    <div class="sheet-foot">
      <AppButton variant="ghost" @click="emit('update:open', false)">{{ cancelText }}</AppButton>
      <AppButton
        :variant="danger ? 'danger' : 'primary'"
        :loading="loading"
        @click="emit('confirm')"
      >
        {{ confirmText }}
      </AppButton>
    </div>
  </AppModal>
</template>
