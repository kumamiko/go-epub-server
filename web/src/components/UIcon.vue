<script setup lang="ts">
import set from '../icons.json'
defineProps<{ name: string }>()
const icons: Record<string, { body: string }> = set.icons
</script>

<template>
  <!-- 仅使用构建时生成的本地图标表。 -->
  <svg class="iconify shrink-0" aria-hidden="true" viewBox="0 0 24 24" width="1em" height="1em" v-html="icons[name.replace(/^i-lucide-/, '')]?.body || ''" />
</template>
