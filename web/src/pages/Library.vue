<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useToast } from '../lib/toast'
import type { Book } from '../lib/api'
import { api, coverUrl, formatDate } from '../lib/api'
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
const hero = computed(
  () => continueBook.value || books.value.find((b) => !b.openedAt && b.available && !b.finished),
)
const heroPct = computed(() => Math.round((hero.value?.percent ?? 0) * 100))
const searchInput = ref<HTMLInputElement>()
const refreshing = ref(false)
const listView = ref(false)
try {
  listView.value = localStorage.getItem('go-epub:view') === 'list'
} catch {
  /* private mode */
}
watch(listView, (v) => {
  try {
    localStorage.setItem('go-epub:view', v ? 'list' : 'grid')
  } catch {
    /* private mode */
  }
})
const filters = computed(
  () =>
    [
      { label: '全部', value: 'all', count: stats.value.total },
      {
        label: '未读',
        value: 'unread',
        count: Math.max(0, stats.value.total - stats.value.reading - stats.value.finished),
      },
      { label: '在读', value: 'reading', count: stats.value.reading },
      { label: '已读', value: 'finished', count: stats.value.finished },
    ] as const,
)
const importOptions = [
  { key: 'browse', icon: 'i-lucide-folder-open', title: '浏览目录', caption: '逐本选择 EPUB 文件' },
  { key: 'path', icon: 'i-lucide-file-text', title: '输入路径', caption: '粘贴图书的完整路径' },
  { key: 'scan', icon: 'i-lucide-scan-text', title: '批量扫描', caption: '导入整个文件夹并自动去重' },
] as const
type ImportTab = (typeof importOptions)[number]['key']
const startTab = ref<ImportTab>('browse')
function showImport(mode: ImportTab) {
  startTab.value = mode
  addOpen.value = true
}
async function refreshShelf() {
  if (refreshing.value) return
  refreshing.value = true
  try {
    const { updated, missing, failed } = await api.refreshAll()
    await loadBooks()
    toast.add({
      title: '书架已刷新',
      description: `更新 ${updated} 本 · 缺失 ${missing.length} 本 · 失败 ${failed.length} 本`,
      icon: 'i-lucide-refresh-cw',
    })
  } catch (e) {
    toast.add({ title: '刷新失败', description: String(e), color: 'error' })
  } finally {
    refreshing.value = false
  }
}
const searchKeys = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘ K' : 'Ctrl+K'
function shortcuts(e: KeyboardEvent) {
  if (
    e.defaultPrevented ||
    e.isComposing ||
    e.altKey ||
    addOpen.value ||
    pendingDelete.value ||
    batchConfirm.value ||
    document.querySelector('dialog[open]')
  )
    return
  const target = e.target as HTMLElement | null
  const editing = target?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target?.tagName || '')
  if (editing && target !== searchInput.value) return
  const find = (e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'k'
  const slash = e.key === '/' && !e.metaKey && !e.ctrlKey && !editing
  if (find || slash) {
    e.preventDefault()
    searchInput.value?.focus()
    searchInput.value?.select()
    return
  }
  if (e.ctrlKey || e.metaKey) return
  if (e.key === 'Escape') {
    if (document.activeElement === searchInput.value) {
      query.value = ''
      searchInput.value?.blur()
    } else if (selecting.value) toggleSelecting()
  }
}
onMounted(() => window.addEventListener('keydown', shortcuts))
onBeforeUnmount(() => window.removeEventListener('keydown', shortcuts))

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
  } catch (e) {
    toast.add({ title: '移除失败', description: String(e), color: 'error' })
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

function resetFilters() {
  query.value = ''
  filter.value = 'all'
}

function onAdded() {
  loadBooks()
}
</script>

<template>
  <div class="library-shell">
    <header class="shelf-nav">
      <nav class="page-wrap">
        <RouterLink to="/" class="brand"
          ><img alt="" src="/favicon.svg" width="34" height="34" /><span>go-epub</span></RouterLink
        >
        <label class="shelf-search">
          <UIcon class="size-4" name="i-lucide-search" />
          <input
            ref="searchInput"
            type="search"
            v-model="query"
            aria-label="搜索书架"
            aria-keyshortcuts="/ Control+k Meta+k"
            :title="`按 / 或 ${searchKeys} 聚焦搜索，Esc 清空`"
            placeholder="搜索书名、作者或路径"
          />
          <button v-if="query" aria-label="清除搜索" @click="query = ''"><UIcon name="i-lucide-x" /></button>
          <template v-else
            ><kbd aria-hidden="true">/</kbd
            ><kbd aria-hidden="true" class="hidden lg:block">{{ searchKeys }}</kbd></template
          >
        </label>
        <div class="flex items-center gap-1 sm:gap-2">
          <AppButton
            variant="ghost"
            square
            title="检查文件变动并刷新"
            :loading="loading || refreshing"
            icon="i-lucide-refresh-cw"
            @click="refreshShelf"
          />
          <AppButton
            variant="ghost"
            square
            title="阅读设置"
            icon="i-lucide-settings-2"
            @click="router.push('/settings')"
          />
          <AppButton
            class="ml-1"
            variant="primary"
            icon="i-lucide-plus"
            title="添加图书"
            @click="showImport('browse')"
          >
            <span class="hidden sm:inline">添加图书</span><span class="sm:hidden">添加</span>
          </AppButton>
        </div>
      </nav>
    </header>

    <main class="page-wrap shelf-main">
      <div v-if="error" class="mb-5 rounded-xl bg-red-50 p-4 text-sm text-red-800" role="alert">{{ error }}</div>
      <div v-if="loading && !books.length" class="shelf-grid">
        <div v-for="n in 6" :key="n" class="aspect-[2/3] animate-pulse rounded-xl bg-black/5" />
      </div>
      <template v-else-if="!books.length">
        <section class="shelf-hero is-empty">
          <div class="hero-copy">
            <p class="hero-kicker">我的书架</p>
            <h1>从第一本书开始</h1>
            <p class="empty-desc">选择本地 EPUB，原文件会留在原来的位置。</p>
            <AppButton variant="primary" size="lg" icon="i-lucide-plus" @click="showImport('browse')"
              >添加图书</AppButton
            >
          </div>
        </section>
        <h2 class="shelf-heading">导入方式</h2>
        <div class="import-options">
          <button v-for="option in importOptions" :key="option.key" @click="showImport(option.key)">
            <span class="import-icon"><UIcon :name="option.icon" class="size-5" /></span>
            <span
              ><strong>{{ option.title }}</strong
              ><small>{{ option.caption }}</small></span
            >
            <UIcon class="ml-auto size-4 opacity-50" name="i-lucide-chevron-right" />
          </button>
        </div>
      </template>
      <template v-else>
        <section v-if="hero && !selecting && !query && filter === 'all' && page === 1" class="shelf-hero">
          <button class="hero-cover" :aria-label="'打开' + hero.title" @click="openBook(hero)">
            <BookCover :title="hero.title" :author="hero.author" dense :src="coverUrl(hero)" />
          </button>
          <div class="hero-copy">
            <div class="hero-kicker">
              <UIcon name="i-lucide-book-open" class="size-4" />
              {{ hero.openedAt ? '继续阅读' : '最近加入' }}
              <span>·</span
              ><span class="font-normal tracking-normal">{{ formatDate(hero.openedAt || hero.addedAt) }}</span>
            </div>
            <h1 class="truncate" :title="hero.title">{{ hero.title }}</h1>
            <p class="truncate text-[13px] opacity-75">
              {{ hero.author || '未知作者' }} <span class="mx-1.5 opacity-60">/</span>
              {{ hero.progressTitle || hero.chapterCount + ' 章' }}
            </p>
            <div class="hero-actions">
              <AppButton variant="primary" @click="openBook(hero)" trailing="i-lucide-arrow-right">{{
                hero.openedAt ? '继续阅读' : '开始阅读'
              }}</AppButton>
              <template v-if="hero.openedAt">
                <div class="hero-track"><span :style="{ width: heroPct + '%' }" /></div>
                <span class="mono-num text-xs">{{ heroPct }}%</span>
              </template>
            </div>
          </div>
        </section>
        <div class="shelf-heading-line">
          <h2 class="shelf-heading">我的书架</h2>
          <div class="shelf-numbers">
            <span>共 {{ stats.total }} 本</span>
            <span><UIcon name="i-lucide-bookmark" /> {{ stats.bookmarks }} 个书签</span>
          </div>
        </div>
        <div class="shelf-tools">
          <div class="shelf-tabs" role="group" aria-label="阅读状态">
            <button
              v-for="f in filters"
              :key="f.value"
              :aria-pressed="filter === f.value"
              @click="filter = f.value"
            >
              {{ f.label }}<span>{{ f.count }}</span>
            </button>
          </div>
          <div class="shelf-actions">
            <MenuButton
              :label="sortLabel"
              :model-value="sortKey"
              :options="SORTS"
              icon="i-lucide-arrow-up-down"
              width="128px"
              @update:model-value="sortKey = $event as never"
            />
            <AppButton
              :variant="selecting ? 'primary' : 'default'"
              size="sm"
              icon="i-lucide-square-check"
              @click="toggleSelecting"
              >{{ selecting ? '完成' : '管理' }}</AppButton
            >
            <div class="view-switch">
              <button title="封面视图" :aria-pressed="!listView" @click="listView = false">
                <UIcon name="i-lucide-layout-grid" />
              </button>
              <button title="列表视图" :aria-pressed="listView" @click="listView = true">
                <UIcon name="i-lucide-list" />
              </button>
            </div>
          </div>
        </div>
        <div v-if="!totalCount" class="no-matches">
          <UIcon name="i-lucide-search" class="size-7 opacity-45" />
          <p>没有匹配的图书</p>
          <AppButton size="sm" @click="resetFilters">清除筛选</AppButton>
        </div>
        <div v-else :class="listView ? 'shelf-list' : 'shelf-grid'">
          <BookCard
            v-for="b in pagedBooks"
            :key="b.id"
            :book="b"
            :list="listView"
            :selectable="selecting"
            :selected="selected.has(b.id)"
            @open="openBook"
            @toggle="toggleSelect($event.id)"
            @remove="pendingDelete = $event"
          />
        </div>

        <div
          v-if="totalCount"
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
          class="on-dark flex items-center gap-1.5 rounded-[var(--radius-lg)] bg-ink-900/95 batch-bar px-2 py-1.5 text-white shadow-[0_18px_40px_-16px_rgba(0,0,0,.7)] backdrop-blur"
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

    <AddBookModal :initial="startTab" v-model:open="addOpen" @added="onAdded" @refresh="loadBooks" />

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
