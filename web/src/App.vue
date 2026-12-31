<script setup lang="ts">
import { ref, watch, nextTick } from 'vue'
import { RouterView } from 'vue-router'
import { notice } from './lib/toast'

const bubble = ref<HTMLElement>()
watch(notice, async (val) => {
  await nextTick()
  const el = bubble.value
  if (!el || !el.showPopover) return
  if (val) el.showPopover()
  else el.hidePopover()
})
</script>

<template>
  <RouterView v-slot="{ Component, route }"><component :is="Component" :key="route.path" /></RouterView>
  <div
    ref="bubble"
    popover="manual"
    role="status"
    aria-live="polite"
    class="notice"
    :class="{ 'is-error': notice?.color === 'error' }"
    @click="notice = null"
  >
    <div v-if="notice" class="flex items-start gap-3">
      <UIcon :name="notice.icon || 'i-lucide-info'" class="mt-0.5 size-4" />
      <div class="min-w-0">
        <b>{{ notice.title }}</b>
        <div v-if="notice.description" class="mt-1 text-xs opacity-85">{{ notice.description }}</div>
      </div>
    </div>
  </div>
</template>
