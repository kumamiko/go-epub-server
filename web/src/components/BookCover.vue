<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { coverStyle } from '../lib/theme'

const props = withDefaults(
  defineProps<{
    title: string
    author?: string
    dense?: boolean
    /** EPUB 内封面缩略图地址；为空或加载失败时回退到 CSS 封面 */
    src?: string
  }>(),
  { author: '', dense: false, src: '' },
)

// 换书时要重置失败状态，否则上一本的 404 会一直挡住下一本的封面
const failed = ref(false)
watch(
  () => props.src,
  () => {
    failed.value = false
  },
)
const showImage = computed(() => !!props.src && !failed.value)

const style = computed(() => coverStyle(props.title + props.author))
const titleSize = computed(() => {
  const n = props.title.length
  if (props.dense) return n > 16 ? 'text-[10px]' : 'text-[11px]'
  if (n > 22) return 'text-[13px]'
  if (n > 14) return 'text-[14px]'
  return 'text-[15.5px]'
})
</script>

<template>
  <div
    class="relative h-full w-full overflow-hidden rounded-[var(--radius-md)] ring-1 ring-black/[0.06] select-none"
    :style="style"
  >
    <!-- 有封面就用真图，铺满整块（比例由卡片控制，两边裁切） -->
    <img
      v-if="showImage"
      :src="src"
      :alt="title"
      loading="lazy"
      decoding="async"
      class="absolute inset-0 h-full w-full object-cover"
      @error="failed = true"
    />
    <template v-else>
      <!-- 纸面高光 -->
      <div class="absolute inset-0 bg-gradient-to-br from-white/[0.14] via-transparent to-black/25" />
      <!-- 书脊 -->
      <div class="absolute inset-y-0 left-0 w-[7px] bg-gradient-to-r from-black/50 via-black/20 to-transparent" />
      <div class="absolute inset-y-0 left-[7px] w-px bg-white/20" />
      <!-- 页口 -->
      <div class="absolute inset-y-1.5 right-0 w-[2px] bg-gradient-to-l from-white/30 to-white/5" />

      <div class="absolute inset-0 flex flex-col justify-between" :class="dense ? 'p-2 pl-3' : 'p-3.5 pl-4'">
        <div class="h-px w-5 bg-white/35" />
        <div>
          <div
            class="font-serif leading-[1.35] text-white/95 [text-wrap:balance]"
            :class="titleSize"
            style="display: -webkit-box; -webkit-line-clamp: 4; -webkit-box-orient: vertical; overflow: hidden"
          >
            {{ title }}
          </div>
          <div v-if="author && !dense" class="mt-2 truncate text-[11px] tracking-wide text-white/50">
            {{ author }}
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
