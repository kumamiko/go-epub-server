<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables/useToast'
import type { Book } from '../lib/api'
import { formatDate } from '../lib/api'
import {
  books,
  clearSelection,
  continueBook,
  deleteSelected,
  error,
  filter,
  goPage,
  loadBooks,
  loading,
  mem,
  page,
  pageItems,
  pageSize,
  PAGE_SIZES,
  pagedBooks,
  query,
  rangeEnd,
  rangeStart,
  removeBook,
  selectAllOnPage,
  selected,
  selecting,
  setPageSize,
  SORTS,
  sortKey,
  stats,
  toggleSelect,
  toggleSelecting,
  totalCount,
  totalPages,
} from '../lib/library'
import BookCard from '../components/BookCard.vue'
import BookCover from '../components/BookCover.vue'
import AddBookModal from '../components/AddBookModal.vue'
import Segmented from '../components/Segmented.vue'
import MenuButton from '../components/MenuButton.vue'
import AppButton from '../components/AppButton.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'

const router = useRouter()
const toast = useToast()

const addOpen = ref(false)
const pendingDelete = ref<Book | null>(null)
const deleting = ref(false)
const batchConfirm = ref(false)
const batchDeleting = ref(false)
const mobileSearch = ref(false)

const hero = computed(() => continueBook.value)
const heroPct = computed(() => Math.round((hero.value?.percent ?? 0) * 100))

const filters = [
  { label: '全部', value: 'all' },
  { label: '在读', value: 'reading' },
  { label: '已读', value: 'finished' },
]

const sortLabel = computed(() => SORTS.find((s) => s.value === sortKey.value)?.label ?? '排序')
const pageSizeOptions = PAGE_SIZES.map((n) => ({ value: String(n), label: `${n} 条/页` }))
const selectedCount = computed(() => selected.size)

// 筛选/排序变化 → 回到第一页
watch([query, filter, sortKey], () => {
  page.value = 1
})

// 总数变化导致页码越界时收敛
watch(totalPages, (n) => {
  if (page.value > n) page.value = n
})

watch(page, () => {
  window.scrollTo({ top: 0, behavior: 'smooth' })
})

onMounted(loadBooks)

function openBook(b: Book) {
  if (selecting.value) {
    toggleSelect(b.id)
    return
  }
  router.push(`/read/${b.id}`)
}

async function confirmDelete() {
  if (!pendingDelete.value) return
  deleting.value = true
  try {
    await removeBook(pendingDelete.value.id)
    pendingDelete.value = null
  } finally {
    deleting.value = false
  }
}

async function confirmBatch() {
  batchDeleting.value = true
  try {
    const n = await deleteSelected()
    batchConfirm.value = false
    toast.add({
      title: `已移除 ${n} 本`,
      description: 'EPUB 文件仍保留在原路径',
      icon: 'i-lucide-circle-check',
    })
  } catch (e) {
    toast.add({
      title: '批量移除失败',
      description: e instanceof Error ? e.message : String(e),
      color: 'error',
    })
  } finally {
    batchDeleting.value = false
  }
}

function closeMobileSearch() {
  mobileSearch.value = false
  query.value = ''
}

function onAdded() {
  loadBooks()
}
</script>

<template>
  <div class="min-h-dvh bg-[var(--app-bg)]">
    <!-- ---------------------------------------------------------- 顶栏 -->
    <header
      class="sticky top-0 z-30 border-b border-[var(--app-line)] bg-[var(--app-bg)]/85 backdrop-blur-xl"
    >
      <div class="mx-auto flex h-[60px] max-w-[1240px] items-center gap-2 px-4 sm:gap-2.5 sm:px-6">
        <RouterLink to="/" class="flex shrink-0 items-center gap-2.5">
          <span
            class="flex size-8 items-center justify-center rounded-[var(--radius-md)] bg-ink-900 text-white shadow-[0_2px_8px_-2px_rgba(27,26,23,.6)]"
          >
            <UIcon name="i-lucide-book-open" class="size-4" />
          </span>
          <span class="hidden flex-col leading-none sm:flex">
            <span class="font-serif text-[16px] tracking-tight text-ink-900">go-epub</span>
            <span class="mt-1 text-[9px] tracking-[0.18em] text-ink-400 uppercase">Library</span>
          </span>
        </RouterLink>

        <div class="ml-5 hidden max-w-[420px] flex-1 md:block">
          <div class="input">
            <UIcon name="i-lucide-search" class="size-3.5 shrink-0 text-[var(--app-subtle)]" />
            <input v-model="query" type="search" placeholder="搜索书名、作者或路径" />
            <button
              v-if="query"
              type="button"
              class="flex size-4 shrink-0 cursor-pointer items-center justify-center rounded-full text-[var(--app-subtle)] hover:text-[var(--app-ink)]"
              aria-label="清除"
              @click="query = ''"
            >
              <UIcon name="i-lucide-x" class="size-3" />
            </button>
          </div>
        </div>

        <div class="ml-auto flex shrink-0 items-center gap-1.5">
          <AppButton
            v-if="!mobileSearch"
            class="md:hidden"
            variant="ghost"
            size="sm"
            square
            icon="i-lucide-search"
            title="搜索"
            @click="mobileSearch = true"
          />
          <AppButton
            class="hidden sm:inline-flex"
            variant="ghost"
            size="sm"
            icon="i-lucide-refresh-cw"
            :loading="loading"
            @click="loadBooks"
          >
            刷新
          </AppButton>
          <AppButton
            class="sm:hidden"
            variant="ghost"
            size="sm"
            square
            icon="i-lucide-refresh-cw"
            title="刷新"
            :loading="loading"
            @click="loadBooks"
          />
          <AppButton variant="primary" size="sm" icon="i-lucide-plus" @click="addOpen = true">
            添加<span class="hidden sm:inline">图书</span>
          </AppButton>
          <AppButton
            variant="ghost"
            size="sm"
            square
            icon="i-lucide-settings"
            title="阅读设置"
            @click="router.push('/settings')"
          />
        </div>
      </div>

      <!-- 移动端搜索行 -->
      <div
        v-if="mobileSearch"
        class="flex items-center gap-2 border-t border-[var(--app-line)] px-4 py-2 md:hidden"
      >
        <div class="input flex-1">
          <UIcon name="i-lucide-search" class="size-3.5 shrink-0 text-[var(--app-subtle)]" />
          <input v-model="query" type="search" autofocus placeholder="搜索书名、作者或路径" />
        </div>
        <AppButton variant="ghost" size="sm" @click="closeMobileSearch">取消</AppButton>
      </div>
    </header>

    <main class="mx-auto max-w-[1240px] px-4 pt-7 pb-16 sm:px-6">
      <!-- ---------------------------------------------------------- 继续阅读 -->
      <section
        v-if="hero && !selecting"
        class="rise on-dark relative overflow-hidden rounded-[var(--radius-xl)] bg-ink-900 text-white shadow-[0_28px_70px_-46px_rgba(27,26,23,.95)]"
      >
        <div
          class="absolute inset-0 bg-[radial-gradient(ellipse_at_12%_-10%,rgba(157,98,52,.45),transparent_58%)]"
        />
        <div
          class="absolute inset-0 opacity-[0.6]"
          style="
            background-image: radial-gradient(circle at 1px 1px, rgba(255, 255, 255, 0.06) 1px, transparent 0);
            background-size: 22px 22px;
          "
        />
        <div class="relative flex items-center gap-8 px-6 py-6 sm:px-8 sm:py-7">
          <div class="min-w-0 flex-1">
            <div class="text-[10px] tracking-[0.24em] text-white/40 uppercase">继续阅读</div>
            <h2 class="mt-2.5 font-serif text-[24px] leading-[1.25] tracking-tight text-white/95 sm:text-[27px]">
              {{ hero.title }}
            </h2>
            <p class="mt-1.5 text-[12px] text-white/50">{{ hero.author || '未知作者' }}</p>

            <div class="mt-4 flex items-center gap-3">
              <div class="h-[3px] w-full max-w-[260px] overflow-hidden rounded-full bg-white/12">
                <div class="h-full rounded-full bg-leather-300/90" :style="{ width: heroPct + '%' }" />
              </div>
              <span class="mono-num shrink-0 text-[11px] text-white/40">{{ heroPct }}%</span>
            </div>
            <p class="mt-2 truncate text-[11px] text-white/45">
              {{ hero.progressTitle || '第 ' + (hero.chapter + 1) + ' 章' }} · 上次阅读
              {{ formatDate(hero.openedAt) }}
            </p>

            <AppButton
              class="mt-5"
              variant="primary"
              size="lg"
              icon="i-lucide-book-open"
              @click="openBook(hero)"
            >
              继续阅读
            </AppButton>
          </div>
          <div class="hidden w-[148px] shrink-0 sm:block">
            <div class="relative aspect-[2/3] rotate-[2deg] drop-shadow-[0_22px_32px_rgba(0,0,0,.55)]">
              <div class="absolute -inset-6 -z-10 rounded-full bg-leather-400/20 blur-2xl" aria-hidden="true" />
              <BookCover
                :title="hero.title"
                :author="hero.author"
                dense
                :src="hero.hasCover ? `/api/books/${hero.id}/cover?v=${hero.mtime}&w=400` : ''"
              />
            </div>
          </div>
        </div>
      </section>

      <!-- ---------------------------------------------------------- 统计 -->
      <div
        v-if="stats.total && !selecting"
        class="mt-6 flex flex-wrap items-center gap-x-5 gap-y-2 text-[12px] text-[var(--app-muted)]"
      >
        <span class="flex items-center gap-1.5">
          <UIcon name="i-lucide-library" class="size-3.5 text-[var(--app-subtle)]" />
          藏书 <b class="mono-num font-semibold text-[var(--app-ink)]">{{ stats.total }}</b> 本
        </span>
        <span class="hidden h-3 w-px bg-[var(--app-line-strong)] sm:block" />
        <span class="flex items-center gap-1.5">
          <UIcon name="i-lucide-bookmark" class="size-3.5 text-[var(--app-subtle)]" />
          在读 <b class="mono-num font-semibold text-[var(--app-ink)]">{{ stats.reading }}</b>
        </span>
        <span class="hidden h-3 w-px bg-[var(--app-line-strong)] sm:block" />
        <span class="flex items-center gap-1.5">
          <UIcon name="i-lucide-circle-check" class="size-3.5 text-[var(--app-subtle)]" />
          已读 <b class="mono-num font-semibold text-[var(--app-ink)]">{{ stats.finished }}</b>
        </span>
        <span class="hidden h-3 w-px bg-[var(--app-line-strong)] sm:block" />
        <span class="flex items-center gap-1.5">
          <UIcon name="i-lucide-scan-text" class="size-3.5 text-[var(--app-subtle)]" />
          书签 <b class="mono-num font-semibold text-[var(--app-ink)]">{{ stats.bookmarks }}</b>
        </span>
      </div>

      <!-- ---------------------------------------------------------- 书架工具栏 -->
      <div class="mt-7 mb-4 flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-baseline gap-2.5">
          <h2 class="text-[13px] font-semibold tracking-tight text-[var(--app-ink)]">书架</h2>
          <span class="text-[11px] text-[var(--app-subtle)]">
            {{ totalCount }} 本{{ query ? '（已筛选）' : '' }}
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <div class="w-full sm:w-[178px]">
            <Segmented v-model="filter" :options="filters" compact />
          </div>
          <MenuButton
            :label="sortLabel"
            :model-value="sortKey"
            :options="SORTS"
            icon="i-lucide-arrow-up-down"
            width="124px"
            @update:model-value="sortKey = $event as never"
          />
          <AppButton
            :variant="selecting ? 'subtle' : 'default'"
            :aria-pressed="selecting"
            size="sm"
            icon="i-lucide-square-check"
            @click="toggleSelecting"
          >
            {{ selecting ? '完成' : '管理' }}
          </AppButton>
        </div>
      </div>

      <div
        v-if="error"
        class="rounded-[var(--radius-md)] border border-[#f0c8c4] bg-[#fdf1f0] px-4 py-3 text-[13px] text-[#9c1c12]"
      >
        {{ error }}
      </div>

      <!-- 骨架 -->
      <div
        v-if="loading && !books.length"
        class="grid grid-cols-2 gap-x-4 gap-y-8 sm:grid-cols-3 sm:gap-x-5 md:grid-cols-4 lg:grid-cols-6"
      >
        <div v-for="i in 6" :key="i" class="animate-pulse">
          <div class="aspect-[2/3] rounded-[var(--radius-md)] bg-ink-900/[0.06]" />
          <div class="mt-3 h-3 w-4/5 rounded bg-ink-900/[0.06]" />
          <div class="mt-2 h-2.5 w-1/2 rounded bg-ink-900/[0.04]" />
        </div>
      </div>

      <!-- 空态 -->
      <div v-else-if="!totalCount" class="mt-2 flex justify-center">
        <div class="panel w-full max-w-[560px] px-9 py-11 text-center">
          <div class="relative mx-auto flex w-fit items-end gap-[3px]">
            <div
              v-for="(s, i) in [
                { c: '#334b46', h: 54 },
                { c: '#6d4126', h: 66 },
                { c: '#445b35', h: 44 },
                { c: '#3a3a55', h: 72 },
                { c: '#7b3344', h: 58 },
              ]"
              :key="i"
              class="w-[13px] rounded-t-[2px] shadow-[inset_-2px_0_0_rgba(255,255,255,0.12)]"
              :style="{ background: s.c, height: s.h + 'px' }"
            />
            <div class="absolute -right-2 -bottom-[3px] -left-2 h-[3px] rounded-full bg-ink-900/10" />
          </div>

          <h3 class="mt-7 font-serif text-[18px] tracking-tight text-[var(--app-ink)]">
            {{ query || filter !== 'all' ? '没有匹配的图书' : '书架还是空的' }}
          </h3>
          <p class="mx-auto mt-2 max-w-[380px] text-[13px] leading-relaxed text-[var(--app-muted)]">
            {{
              query || filter !== 'all'
                ? '换个关键词，或切换到「全部」再看看。'
                : '添加服务器上已有的 EPUB：可以浏览目录挑选，也可以扫描整个书库文件夹。文件不会被复制，只登记路径。'
            }}
          </p>
          <div class="mt-6 flex items-center justify-center gap-2">
            <AppButton variant="primary" icon="i-lucide-plus" @click="addOpen = true">添加图书</AppButton>
            <AppButton
              variant="default"
              icon="i-lucide-sliders-horizontal"
              @click="router.push('/settings')"
            >
              阅读设置
            </AppButton>
          </div>
          <p
            class="mt-6 border-t border-[var(--app-line)] pt-3.5 text-[11px] leading-relaxed text-[var(--app-faint)]"
          >
            支持 EPUB 2 / EPUB 3；图片按需加载，正文与目录在服务端解析
          </p>
        </div>
      </div>

      <!-- 网格 + 分页 -->
      <template v-else>
        <div class="grid grid-cols-2 gap-x-4 gap-y-8 sm:grid-cols-3 sm:gap-x-5 md:grid-cols-4 lg:grid-cols-6">
          <BookCard
            v-for="b in pagedBooks"
            :key="b.id"
            :book="b"
            :selectable="selecting"
            :selected="selected.has(b.id)"
            @open="openBook"
            @toggle="toggleSelect($event.id)"
            @remove="pendingDelete = $event"
          />
        </div>

        <div
          class="mt-10 flex flex-wrap items-center justify-between gap-x-3 gap-y-3 border-t border-[var(--app-line)] pt-4"
        >
          <span class="text-[11px] text-[var(--app-subtle)]">
            第 {{ rangeStart }}–{{ rangeEnd }} 本，共 {{ totalCount }} 本
          </span>

          <div class="pager">
            <button
              type="button"
              class="pager-btn"
              :disabled="page <= 1"
              title="上一页"
              aria-label="上一页"
              @click="goPage(page - 1)"
            >
              <UIcon name="i-lucide-chevron-left" class="size-3.5" />
            </button>

            <!-- 窄屏只显示页码状态 -->
            <span class="mono-num px-2 text-[12px] text-[var(--app-muted)] sm:hidden">
              {{ page }} / {{ totalPages }}
            </span>

            <template v-for="(it, i) in pageItems" :key="i">
              <span v-if="it === '...'" class="hidden px-1 text-[11px] text-[var(--app-faint)] sm:inline">…</span>
              <button
                v-else
                type="button"
                class="pager-btn hidden sm:inline-flex"
                :aria-current="it === page ? 'page' : undefined"
                @click="goPage(Number(it))"
              >
                {{ it }}
              </button>
            </template>

            <button
              type="button"
              class="pager-btn"
              :disabled="page >= totalPages"
              title="下一页"
              aria-label="下一页"
              @click="goPage(page + 1)"
            >
              <UIcon name="i-lucide-chevron-right" class="size-3.5" />
            </button>
          </div>

          <MenuButton
            :label="pageSize + ' 条/页'"
            :model-value="String(pageSize)"
            :options="pageSizeOptions"
            width="116px"
            @update:model-value="setPageSize(Number($event))"
          />
        </div>
      </template>

      <!-- 页脚 -->
      <footer
        class="mt-16 flex flex-wrap items-center gap-x-5 gap-y-1.5 border-t border-[var(--app-line)] pt-5 text-[11px] text-[var(--app-faint)]"
      >
        <span>go-epub · 本地 EPUB 阅读服务</span>
        <span class="mono-num">堆内存 {{ (mem.heapAllocMB ?? 0).toFixed(1) }} MB</span>
        <span class="mono-num">goroutine {{ mem.goroutines ?? 0 }}</span>
        <span class="ml-auto">数据存放于服务端 data 目录</span>
      </footer>
    </main>

    <!-- ---------------------------------------------------------- 多选操作条 -->
    <transition
      enter-active-class="transition duration-200 ease-out"
      enter-from-class="translate-y-4 opacity-0"
      leave-active-class="transition duration-150 ease-in"
      leave-to-class="translate-y-4 opacity-0"
    >
      <div v-if="selecting" class="fixed inset-x-0 bottom-5 z-40 flex justify-center px-4">
        <div
          class="on-dark flex items-center gap-1.5 rounded-[var(--radius-lg)] bg-ink-900/95 px-2 py-1.5 text-white shadow-[0_18px_40px_-16px_rgba(0,0,0,.7)] backdrop-blur"
        >
          <span class="mono-num px-1.5 text-[12px]">已选 {{ selectedCount }} 本</span>
          <AppButton variant="ghost" size="sm" @click="selectAllOnPage">全选本页</AppButton>
          <AppButton variant="ghost" size="sm" @click="clearSelection">取消</AppButton>
          <AppButton
            variant="danger"
            size="sm"
            icon="i-lucide-trash"
            :disabled="!selectedCount"
            @click="batchConfirm = true"
          >
            移除
          </AppButton>
        </div>
      </div>
    </transition>

    <AddBookModal v-model:open="addOpen" @added="onAdded" @refresh="loadBooks" />

    <!-- 单个删除确认 -->
    <ConfirmDialog
      :open="!!pendingDelete"
      title="从书架移除"
      confirm-text="移除"
      danger
      :loading="deleting"
      @update:open="(v) => !v && (pendingDelete = null)"
      @confirm="confirmDelete"
    >
      将移除《{{ pendingDelete?.title }}》的登记信息、阅读进度与书签。服务器上的 EPUB 文件不受影响。
    </ConfirmDialog>

    <!-- 批量删除确认 -->
    <ConfirmDialog
      :open="batchConfirm"
      :title="`移除 ${selectedCount} 本图书`"
      :confirm-text="`移除 ${selectedCount} 本`"
      danger
      :loading="batchDeleting"
      @update:open="(v) => !v && (batchConfirm = false)"
      @confirm="confirmBatch"
    >
      将移除这些书的登记信息、阅读进度与书签，<span class="text-[var(--app-ink-2)]">
        不会删除磁盘上的 EPUB 文件</span
      >。之后可随时重新扫描目录加回来。
    </ConfirmDialog>
  </div>
</template>
