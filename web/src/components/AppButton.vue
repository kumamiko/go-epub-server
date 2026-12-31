<script setup lang="ts">
/**
 * 全站唯一按钮：所有位置都用它，保证高度 / 圆角 / 字号 / hover 一致。
 * 变体：primary（主操作，松绿色实心）· default（次要，白底细边）· ghost（三级，透明）
 *       subtle（浅底）· danger（危险实心）· danger-ghost（危险文字）
 */
withDefaults(
  defineProps<{
    variant?: 'primary' | 'default' | 'ghost' | 'subtle' | 'danger' | 'danger-ghost' | 'light'
    size?: 'sm' | 'md' | 'lg'
    icon?: string
    trailing?: string
    square?: boolean
    loading?: boolean
    disabled?: boolean
    type?: 'button' | 'submit'
    title?: string
  }>(),
  {
    variant: 'default',
    size: 'md',
    icon: '',
    trailing: '',
    square: false,
    loading: false,
    disabled: false,
    type: 'button',
    title: '',
  },
)
</script>

<template>
  <button
    :type="type"
    class="ctl"
    :class="[`ctl-${variant}`, size !== 'md' && `ctl-${size}`, square && 'ctl-square']"
    :disabled="disabled || loading"
    :title="title"
    :aria-label="square && title ? title : undefined"
  >
    <UIcon v-if="loading" name="i-lucide-loader-circle" class="spin-slow size-3.5" />
    <UIcon v-else-if="icon" :name="icon" class="size-3.5" />
    <slot />
    <UIcon v-if="trailing" :name="trailing" class="size-3.5" />
  </button>
</template>
