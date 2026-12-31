<script setup lang="ts">
import { ref } from 'vue'

interface Option {
  value: string
  label: string
}

withDefaults(
  defineProps<{
    label: string
    modelValue: string
    options: Option[]
    icon?: string
    width?: string
  }>(),
  { icon: '', width: '136px' },
)
const emit = defineEmits<{ 'update:modelValue': [string] }>()

const open = ref(false)

function pick(v: string) {
  emit('update:modelValue', v)
  open.value = false
}
</script>

<template>
  <div class="menu" @keydown.esc.stop="open = false">
    <button type="button" class="ctl ctl-default ctl-sm" :aria-expanded="open" @click="open = !open">
      <UIcon v-if="icon" :name="icon" class="size-3.5 text-[var(--c-subtle)]" />
      <span class="whitespace-nowrap">{{ label }}</span>
      <UIcon
        name="i-lucide-chevron-down"
        class="size-3 text-[var(--c-subtle)] transition-transform duration-150"
        :class="open ? 'rotate-180' : ''"
      />
    </button>

    <template v-if="open">
      <div class="fixed inset-0 z-40" @click="open = false" />
      <div class="menu-pop" :style="{ width }">
        <button
          v-for="o in options"
          :key="o.value"
          type="button"
          class="menu-item"
          :data-on="o.value === modelValue"
          @click="pick(o.value)"
        >
          <span class="flex-1 truncate">{{ o.label }}</span>
          <UIcon v-if="o.value === modelValue" name="i-lucide-check" class="size-3 shrink-0" />
        </button>
      </div>
    </template>
  </div>
</template>
