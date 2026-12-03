<script setup lang="ts">
interface Option {
  label: string
  value: string | number
  icon?: string
}

withDefaults(defineProps<{ modelValue: string | number; options: Option[]; compact?: boolean }>(), {
  compact: false,
})
const emit = defineEmits<{ 'update:modelValue': [string | number] }>()
</script>

<template>
  <div class="seg" :class="compact && 'seg-compact'" role="tablist">
    <button
      v-for="opt in options"
      :key="opt.value"
      type="button"
      role="tab"
      :aria-selected="modelValue === opt.value"
      class="seg-item"
      @click="emit('update:modelValue', opt.value)"
    >
      <UIcon v-if="opt.icon" :name="opt.icon" class="size-3.5" />
      {{ opt.label }}
    </button>
  </div>
</template>
