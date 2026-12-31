<script setup lang="ts">
import { ref, watch, onBeforeUnmount, nextTick } from 'vue'
const props = withDefaults(defineProps<{ open: boolean; width?: string }>(), { width: 'max-w-[440px]' })
const emit = defineEmits<{ 'update:open': [boolean] }>()
const modal = ref<HTMLDialogElement>()
watch(
  () => props.open,
  async () => {
    await nextTick()
    const el = modal.value
    if (!el) return
    if (props.open && !el.open) el.showModal()
    if (!props.open && el.open) el.close()
  },
  { immediate: true },
)
onBeforeUnmount(() => modal.value?.close())
</script>

<template>
  <Teleport to="body">
    <dialog
      ref="modal"
      class="app-dialog"
      :class="width"
      aria-labelledby="sheet-title"
      @cancel.prevent="emit('update:open', false)"
      @click.self="emit('update:open', false)"
    >
      <div class="sheet" v-if="open"><slot /></div>
    </dialog>
  </Teleport>
</template>
