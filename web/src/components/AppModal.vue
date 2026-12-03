<script setup lang="ts">
/**
 * 统一弹窗外壳：遮罩、圆角、阴影、内边距全站一致。
 * 内部按 .sheet-head / .sheet-body / .sheet-foot 三段式排版。
 */
withDefaults(
  defineProps<{
    open: boolean
    width?: string
  }>(),
  { width: 'max-w-[440px]' },
)
const emit = defineEmits<{ 'update:open': [boolean] }>()
</script>

<template>
  <UModal
    :open="open"
    :ui="{
      overlay: 'bg-ink-950/40 backdrop-blur-[3px]',
      content: `p-0 overflow-hidden rounded-[16px] bg-[var(--app-surface)] ring-0 shadow-none ${width}`,
    }"
    @update:open="emit('update:open', $event)"
  >
    <template #content>
      <div class="sheet">
        <slot />
      </div>
    </template>
  </UModal>
</template>
