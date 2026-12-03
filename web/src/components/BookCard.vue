<script setup lang="ts">
import { computed } from 'vue'
import type { Book } from '../lib/api'
import { formatSize } from '../lib/api'
import BookCover from './BookCover.vue'

const props = withDefaults(
  defineProps<{
    book: Book
    selectable?: boolean
    selected?: boolean
  }>(),
  { selectable: false, selected: false },
)
const emit = defineEmits<{ open: [Book]; remove: [Book]; toggle: [Book] }>()

// 进度条反映「上次读到的位置」。读完后再回去翻，位置变了这里也要跟着变，
// 「读完过」这个事实由右上角角标表达，两者不能互相覆盖
const pct = computed(() => Math.round(props.book.percent * 100))
const started = computed(() => props.book.openedAt > 0 || props.book.percent > 0)
// 带上 mtime 与目标宽度：换了同名文件、或改了缩略图规格时，URL 变化，浏览器不会拿旧图。
// 宽度需与后端 thumb.MaxWidth 保持一致。
const COVER_WIDTH = 400
const coverSrc = computed(() =>
  props.book.hasCover
    ? `/api/books/${props.book.id}/cover?v=${props.book.mtime}&w=${COVER_WIDTH}`
    : '',
)

function onClick() {
  if (props.selectable) emit('toggle', props.book)
  else emit('open', props.book)
}
</script>

<template>
  <div class="group relative">
    <button type="button" class="block w-full cursor-pointer text-left outline-none" @click="onClick">
      <div
        class="relative aspect-[2/3] w-full rounded-[var(--radius-md)] transition-[transform,box-shadow] duration-300 group-hover:-translate-y-1 group-hover:shadow-[0_18px_32px_-18px_rgba(27,26,23,0.55)]"
        :class="
          selectable && selected
            ? 'shadow-[0_0_0_2px_var(--app-bg),0_0_0_4px_var(--app-accent)]'
            : 'shadow-[0_6px_16px_-10px_rgba(27,26,23,0.45)]'
        "
      >
        <BookCover :title="book.title" :author="book.author" :src="coverSrc" />

        <!-- 悬停遮罩（多选模式下不显示） -->
        <div
          v-if="!selectable"
          class="absolute inset-0 flex flex-col items-center justify-center gap-2 rounded-[var(--radius-md)] bg-ink-950/45 opacity-0 backdrop-blur-[2px] transition-opacity duration-200 group-hover:opacity-100"
        >
          <span
            class="flex h-7 items-center gap-1.5 rounded-full bg-[var(--app-surface)] px-3 text-[12px] font-medium text-[var(--app-ink)] shadow-sm"
          >
            <UIcon name="i-lucide-book-open" class="size-3.5" />
            {{ started ? '继续阅读' : '开始阅读' }}
          </span>
          <span class="rounded-full bg-white/15 px-2.5 py-1 text-[11px] text-white/85 backdrop-blur-sm">
            {{ book.chapterCount }} 章 · {{ formatSize(book.size) }}
          </span>
        </div>

        <!-- 多选勾选框 -->
        <span
          v-else
          class="absolute top-2 left-2 flex size-6 items-center justify-center rounded-full border transition"
          :class="
            selected
              ? 'border-[var(--app-accent)] bg-[var(--app-accent)] text-white shadow-sm'
              : 'border-white/70 bg-black/25 text-transparent backdrop-blur-sm'
          "
        >
          <UIcon name="i-lucide-check" class="size-3.5" />
        </span>

        <span v-if="book.finished && !selectable" class="badge badge-solid absolute top-2 right-2">已读完</span>
        <span
          v-else-if="!book.available && !selectable"
          class="badge absolute top-2 right-2 bg-[var(--c-danger)] text-white"
        >
          文件缺失
        </span>
      </div>
    </button>

    <div class="mt-2.5">
      <h3 class="truncate text-[13px] leading-[1.45] font-medium text-[var(--app-ink)]" :title="book.title">
        {{ book.title }}
      </h3>
      <p class="mt-0.5 truncate text-[11px] text-[var(--app-muted)]">{{ book.author || '未知作者' }}</p>
      <div class="mt-2 flex items-center gap-2">
        <div class="h-[3px] flex-1 overflow-hidden rounded-full bg-[rgba(27,26,23,0.08)]">
          <div
            class="h-full rounded-full transition-all duration-500"
            :class="book.finished && pct >= 100 ? 'bg-[#6b8f4e]' : 'bg-[var(--app-accent)]'"
            :style="{ width: Math.max(pct, started ? 2 : 0) + '%' }"
          />
        </div>
        <span class="mono-num w-8 shrink-0 text-right text-[10px] text-[var(--app-subtle)]">
          {{ started ? pct + '%' : '未读' }}
        </span>
      </div>
    </div>

    <!-- 单个删除（多选模式下隐藏） -->
    <button
      v-if="!selectable"
      type="button"
      class="hover-reveal absolute top-2 left-2 flex size-6 cursor-pointer items-center justify-center rounded-full bg-black/35 text-white/80 backdrop-blur-sm transition-colors hover:bg-[var(--c-danger)] hover:text-white"
      title="从书架移除"
      @click.stop="emit('remove', book)"
    >
      <UIcon name="i-lucide-x" class="size-3.5" />
    </button>
  </div>
</template>
