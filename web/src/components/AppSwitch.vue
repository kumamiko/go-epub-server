<script setup lang="ts">
/** 统一开关：外观由 .switch 决定，跟随所在皮肤（书库浅色 / 阅读器主题色） */
withDefaults(
  defineProps<{
    modelValue: boolean
    disabled?: boolean
    label?: string
  }>(),
  { disabled: false, label: '' },
)
const emit = defineEmits<{ 'update:modelValue': [boolean] }>()
</script>

<template>
  <button
    type="button"
    role="switch"
    class="switch"
    :aria-checked="modelValue"
    :aria-label="label || undefined"
    :disabled="disabled"
    @click="emit('update:modelValue', !modelValue)"
  />
</template>
