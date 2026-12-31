<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    modelValue: number
    min: number
    max: number
    step?: number
    label: string
    unit?: string
    format?: (v: number) => string
    /** 兼容旧调用；颜色现在由 --c-accent 自动跟随主题 */
    accent?: string
  }>(),
  { step: 1, unit: '', accent: '' },
)
const emit = defineEmits<{ 'update:modelValue': [number] }>()

const pct = computed(() => {
  const span = props.max - props.min
  if (span <= 0) return 0
  return Math.min(100, Math.max(0, ((props.modelValue - props.min) / span) * 100))
})
const display = computed(() =>
  props.format ? props.format(props.modelValue) : `${props.modelValue}${props.unit}`,
)

function onInput(e: Event) {
  emit('update:modelValue', Number((e.target as HTMLInputElement).value))
}
</script>

<template>
  <div class="py-[7px]">
    <div class="mb-1 flex items-baseline justify-between gap-3">
      <span class="text-[12px] text-[var(--c-muted)]">{{ label }}</span>
      <span class="mono-num text-[11px] text-[var(--c-subtle)]">{{ display }}</span>
    </div>
    <input
      class="ui-range"
      type="range"
      :aria-label="label"
      :min="min"
      :max="max"
      :step="step"
      :value="modelValue"
      :style="{ '--range-pct': pct + '%' }"
      @input="onInput"
    />
  </div>
</template>
