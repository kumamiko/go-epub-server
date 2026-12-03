<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables/useToast'
import {
  api,
  formatDate,
  type BookDetail,
  type Bookmark,
  type ChapterContent,
  type TocItem,
} from '../lib/api'
import { settings } from '../lib/settings'
import { fontOf, readerVars, themeOf } from '../lib/theme'
import TypographyPanel from '../components/TypographyPanel.vue'
import Segmented from '../components/Segmented.vue'
import AppButton from '../components/AppButton.vue'

const route = useRoute()
const router = useRouter()
const toast = useToast()

const bookId = Number(route.params.id)

const detail = ref<BookDetail | null>(null)
const chapter = ref<ChapterContent | null>(null)
const index = ref(0)
const fatal = ref('')
const chapterError = ref('')
const loadingChapter = ref(false)
const booting = ref(true)
const sidebarOpen = ref(window.innerWidth >= 1180)
const tab = ref<'toc' | 'bookmarks'>('toc')
// 本次跳转使用的目录锚点（决定取哪一段的标题）
const sectionAnchor = ref('')
const settingsOpen = ref(false)
const bookmarks = ref<Bookmark[]>([])
const scroller = ref<HTMLElement | null>(null)
const bodyEl = ref<HTMLElement | null>(null)
const scrollFrac = ref(0)
const atTop = ref(true)
const isFullscreen = ref(false)

const theme = computed(() => themeOf(settings.theme))
const cssVars = computed(() => readerVars(settings))
const overall = computed(() => {
  const count = detail.value?.chapterCount || 1
  if (count <= 0) return 0
  // 末章读到章末就是读完了：章节短于一屏时没有滚动动作，只能靠这条兜底
  if (index.value >= count - 1 && scrollFrac.value >= 1) return 1
  return Math.min(1, (index.value + scrollFrac.value) / count)
})

// ---------------------------------------------------------------- 目录树
// EPUB 的 nav/ncx 本来就是多级结构，拍平成列表会丢掉层级关系。
// 这里保留父子关系：按层缩进渲染成树，有子项的节点可折叠。
// 缩进最深 4 级 —— 再深的册子标题会被挤得只剩三四个字，不如压平。
const TOC_MAX_DEPTH = 4
// 每级缩进量
const TOC_PAD = 2
const TOC_STEP = 16

interface TocNode {
  id: number
  title: string
  chapter: number
  anchor?: string
  depth: number
  parent: number
  children: TocNode[]
}

const tocTree = computed<TocNode[]>(() => {
  let seq = 0
  const build = (items: TocItem[] = [], depth = 0, parent = -1): TocNode[] =>
    items.map((it) => {
      const node: TocNode = {
        id: seq++,
        title: (it.title || '').replace(/\s+/g, ' ').trim(),
        chapter: it.chapter,
        anchor: it.anchor,
        depth: Math.min(depth, TOC_MAX_DEPTH),
        parent,
        children: [],
      }
      node.children = build(it.children || [], depth + 1, node.id)
      return node
    })
  return build(detail.value?.toc || [])
})

// 全量节点（含被折叠起来的），用于定位当前章节的祖先链
const tocAll = computed(() => {
  const out: TocNode[] = []
  const walk = (nodes: TocNode[]) => {
    for (const n of nodes) {
      out.push(n)
      walk(n.children)
    }
  }
  walk(tocTree.value)
  return out
})

// 用户手动折叠的分支。默认全部展开：宁可长一点，也不要让人以为书里只有几个章节
const collapsed = ref(new Set<number>())

interface TocRow extends TocNode {
  open: boolean
}

// 渲染用行：跳过被折叠分支的子节点。
// 层级只靠缩进和字色深浅表达 —— 竖线/横线连接在 300px 的侧栏里太吵，去掉了。
const tocRows = computed<TocRow[]>(() => {
  const out: TocRow[] = []
  const walk = (nodes: TocNode[]) => {
    for (const n of nodes) {
      const open = n.children.length > 0 && !collapsed.value.has(n.id)
      out.push({ ...n, open })
      if (open) walk(n.children)
    }
  }
  walk(tocTree.value)
  return out
})

// 目录高亮：优先记住用户点击的条目，否则定位到当前章节的第一个条目
const tocClickId = ref(-1)
const activeTocId = computed(() => {
  const all = tocAll.value
  if (!all.length) return -1
  const clicked = all.find((n) => n.id === tocClickId.value && n.chapter === index.value)
  if (clicked) return clicked.id
  const exact = all.find((n) => n.chapter === index.value)
  if (exact) return exact.id
  let best = -1
  for (const n of all) {
    if (n.chapter >= 0 && n.chapter <= index.value) best = n.id
  }
  return best
})

function toggleToc(id: number) {
  const next = new Set(collapsed.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  collapsed.value = next
}

// 读到折叠分支里的章节时，把祖先链展开，否则高亮项根本不在 DOM 里
function revealTocAncestors(id: number) {
  if (id < 0) return
  const byId = new Map(tocAll.value.map((n) => [n.id, n]))
  let parent = byId.get(id)?.parent ?? -1
  let next: Set<number> | null = null
  for (let guard = 0; parent >= 0 && guard < 16; guard++) {
    if (collapsed.value.has(parent)) {
      next ??= new Set(collapsed.value)
      next.delete(parent)
    }
    parent = byId.get(parent)?.parent ?? -1
  }
  if (next) collapsed.value = next
}

// 章节标题的取用策略：
// 1) 若正文前几段里有标题块（h1~h4、短文本），优先用它 —— 比目录标签更贴近正文
// 2) 显示自绘标题时，把该标题块从正文中摘掉，避免同一标题出现两次
// 3) 关闭「正文显示章节标题」时保留正文里的标题块，此时它是唯一标题
const normTitle = (s: string) => s.replace(/[\s\u3000·:：.、,，!！?？]/g, '').toLowerCase()

// 从目录锚点跳转时，标题要取该锚点所在小节的标题，而不是整个文件的第一个标题
const headingInfo = computed(() => {
  const list = chapter.value?.blocks || []
  if (!list.length) return null
  const bookTitle = normTitle(detail.value?.title || '')

  const anchor = sectionAnchor.value
  const anchorIdx = anchor ? list.findIndex((b) => b.a === anchor) : -1
  const start = anchorIdx >= 0 ? anchorIdx : 0
  const end = Math.min(list.length, start + (anchorIdx >= 0 ? 4 : 3))

  const chapterTitle = normTitle(chapter.value?.title || '')

  for (let i = start; i < end; i++) {
    const b = list[i]
    const text = b.x.replace(/\s+/g, ' ').trim()
    if (!text || text.length > 120) continue
    const n = normTitle(text)
    // 与书名相同的标题多为装饰性页眉，跳过继续找
    if (bookTitle && n === bookTitle) continue
    if (['h1', 'h2', 'h3', 'h4'].includes(b.t)) return { index: i, text }
    // 少数 EPUB 用 <p class="title"> 充当标题：仅在文字与目录标题吻合时认定为标题
    if (b.t === 'p' && chapterTitle && (n === chapterTitle || (n.length >= 4 && chapterTitle.includes(n)))) {
      return { index: i, text }
    }
  }
  return null
})

const displayTitle = computed(
  () => headingInfo.value?.text || chapter.value?.title || `第 ${index.value + 1} 节`,
)

const blocks = computed(() => {
  const list = chapter.value?.blocks || []
  if (!chapter.value || !settings.chapterTitle) return list
  const h = headingInfo.value
  if (!h) return list
  const target = normTitle(h.text)
  const out: typeof list = []
  let carry = ''
  for (let i = 0; i < list.length; i++) {
    const b = list[i]
    const isTitle = i === h.index
    // 紧随其后、文字相同的块（少数 EPUB 会重复一次）一并去掉
    const isDup = i > h.index && i <= h.index + 2 && normTitle(b.x) === target
    if (isTitle || isDup) {
      if (b.a && !carry) carry = b.a // 锚点顺延给下一块，保证目录跳转仍能定位
      continue
    }
    out.push(carry ? { ...b, a: carry } : b)
    carry = ''
  }
  return out
})

// ---------------------------------------------------------------- 数据加载

async function boot() {
  booting.value = true
  try {
    detail.value = await api.getBook(bookId)
    if (!detail.value.available) {
      fatal.value = `EPUB 文件已不存在：${detail.value.path}`
      return
    }
    const start = Math.min(Math.max(detail.value.chapter, 0), detail.value.chapterCount - 1)
    await goTo(start, undefined, detail.value.openedAt ? detail.value.offset : 0)
    loadBookmarks()
  } catch (e) {
    fatal.value = e instanceof Error ? e.message : String(e)
  } finally {
    booting.value = false
  }
}

async function goTo(idx: number, anchor?: string, offset?: number) {
  if (!detail.value) return
  if (idx < 0 || idx >= detail.value.chapterCount) return
  loadingChapter.value = true
  chapterError.value = ''
  sectionAnchor.value = anchor || ''
  try {
    const c = await api.chapter(detail.value.id, idx)
    chapter.value = c
    index.value = idx
    await nextTick()
    // 首次进入时正文区还停在「正在载入」，DOM 里没有内容，此时量的高度是 0，
    // scrollTop 根本设不进去 —— 必须先把 booting 关掉再等一帧
    if (booting.value) {
      booting.value = false
      await nextTick()
    }
    const el = scroller.value
    if (el) {
      if (anchor) {
        restoreTarget = null
        const target = el.querySelector<HTMLElement>(`[data-a="${cssEscape(anchor)}"]`)
        el.scrollTop = target ? target.offsetTop - 96 : 0
      } else if (offset !== undefined && offset > 0) {
        restoreTarget = offset
        applyRestore()
      } else {
        restoreTarget = null
        el.scrollTop = 0
      }
      syncScroll()
    }
    setTimeout(() => scrollActiveIntoView(), 60)
  } catch (e) {
    chapterError.value = e instanceof Error ? e.message : String(e)
    chapter.value = null
  } finally {
    loadingChapter.value = false
  }
}

// restoreTarget 记录「这次打开要回到本章的哪个比例」。
// 图片懒加载会不断改变正文高度，位置设一次之后还会漂，需要跟着重新对齐。
let restoreTarget: number | null = null

// applyRestore 按当前可滚动高度把位置落到目标比例
function applyRestore() {
  const el = scroller.value
  if (restoreTarget === null || !el) return
  const max = el.scrollHeight - el.clientHeight
  if (max <= 0) return
  const top = Math.round(restoreTarget * max)
  if (Math.abs(el.scrollTop - top) < 2) return
  el.scrollTop = top
}

function cssEscape(s: string) {
  return s.replace(/["\\]/g, '\\$&')
}

async function loadBookmarks() {
  try {
    const { bookmarks: list } = await api.listBookmarks(bookId)
    bookmarks.value = list
  } catch {
    /* 忽略 */
  }
}

// ---------------------------------------------------------------- 进度

function syncScroll() {
  const el = scroller.value
  if (!el) return
  const max = el.scrollHeight - el.clientHeight
  if (max <= 1) {
    // 整章内容不足一屏（末章、后记、版权页常见）：没有滚动空间可表达进度，
    // 但内容既然全在眼前，就等同于读到了章末
    scrollFrac.value = 1
  } else if (el.scrollTop >= max - 2) {
    // 距底部 2px 内直接算到底：亚像素、移动端地址栏收缩都会差这么一点
    scrollFrac.value = 1
  } else {
    scrollFrac.value = Math.min(1, Math.max(0, el.scrollTop / max))
  }
  atTop.value = el.scrollTop < 12
}

// 只用于「返回书架」与「路由离开」之间的去重，避免同一位置连发两次请求
let lastSave = 0

function currentPayload() {
  // percent 直接取 overall，保证"界面显示的"和"存进库的"始终是同一个数
  return {
    chapter: index.value,
    offset: scrollFrac.value,
    percent: overall.value,
    title: displayTitle.value || chapter.value?.title || '',
    finished: overall.value >= 1,
  }
}

function saveProgress() {
  if (!detail.value) return
  lastSave = Date.now()
  const p = currentPayload()
  api.saveProgress(detail.value.id, p).catch(() => {})
  if (detail.value.percent !== p.percent) detail.value.percent = p.percent
}



function onScroll() {
  // 滚动事件也可能由程序设置 scrollTop 触发，只有位置偏离目标才算用户真的滚走了
  if (restoreTarget !== null) {
    const el = scroller.value
    const max = el ? el.scrollHeight - el.clientHeight : 0
    const target = max > 0 ? restoreTarget * max : 0
    if (!el || Math.abs(el.scrollTop - target) >= 4) restoreTarget = null
  }
  // 只更新界面，不写库：进度统一在离开阅读器时保存一次
  syncScroll()
}

// ---------------------------------------------------------------- 书签

function visibleSnippet(): string {
  const el = scroller.value
  if (!el) return (chapter.value?.blocks[0]?.x || '').slice(0, 90)
  const nodes = el.querySelectorAll<HTMLElement>('.reader-body .blk')
  const line = el.getBoundingClientRect().top + 96
  for (const n of Array.from(nodes)) {
    if (n.getBoundingClientRect().bottom > line) {
      return (n.textContent || '').replace(/\s+/g, ' ').trim().slice(0, 90)
    }
  }
  return ''
}

async function addBookmark() {
  if (!chapter.value || !detail.value) return
  const p = currentPayload()
  try {
    const bm = await api.addBookmark(bookId, {
      chapter: index.value,
      offset: p.offset,
      percent: p.percent,
      title: chapter.value.title,
      snippet: visibleSnippet(),
    })
    bookmarks.value = [...bookmarks.value, bm].sort((a, b) => a.chapter - b.chapter || a.offset - b.offset)
    tab.value = 'bookmarks'
    sidebarOpen.value = true
    toast.add({ title: '已添加书签', description: `${Math.round(p.percent * 100)}% · ${chapter.value.title}`, icon: 'i-lucide-bookmark' })
  } catch (e) {
    toast.add({ title: '添加书签失败', description: String(e), color: 'error' })
  }
}

async function removeBookmark(bm: Bookmark) {
  try {
    await api.deleteBookmark(bm.id)
    bookmarks.value = bookmarks.value.filter((b) => b.id !== bm.id)
  } catch (e) {
    toast.add({ title: '删除书签失败', description: String(e), color: 'error' })
  }
}

function gotoBookmark(bm: Bookmark) {
  goTo(bm.chapter, undefined, bm.offset)
}

// ---------------------------------------------------------------- 图片

// 图片走资源接口按需取，正文 JSON 里只放压缩包内路径
function assetUrl(src?: string): string {
  if (!src) return ''
  return `/api/books/${bookId}/asset?path=${encodeURIComponent(src)}`
}

const lightbox = ref('')

function openImage(src?: string) {
  const url = assetUrl(src)
  if (url) lightbox.value = url
}

function closeImage() {
  lightbox.value = ''
}

// ---------------------------------------------------------------- 交互

function scrollActiveIntoView() {
  if (tab.value !== 'toc' || !sidebarOpen.value) return
  revealTocAncestors(activeTocId.value)
  nextTick(() => {
    const el = document.querySelector<HTMLElement>(`[data-toc="${activeTocId.value}"]`)
    el?.scrollIntoView({ block: 'nearest' })
  })
}

function toggleFullscreen() {
  if (document.fullscreenElement) {
    document.exitFullscreen()
  } else {
    document.documentElement.requestFullscreen?.()
  }
}

function onFullscreenChange() {
  isFullscreen.value = !!document.fullscreenElement
}

function onKey(e: KeyboardEvent) {
  const target = e.target as HTMLElement
  if (target && /input|textarea|select/i.test(target.tagName)) return
  switch (e.key) {
    case 'ArrowLeft':
    case 'PageUp':
      if (e.key === 'ArrowLeft') { e.preventDefault(); prev() }
      break
    case 'ArrowRight':
    case 'PageDown':
      if (e.key === 'ArrowRight') { e.preventDefault(); next() }
      break
    case 'b':
      addBookmark()
      break
    case 'Escape':
      if (lightbox.value) {
        closeImage()
        break
      }
      settingsOpen.value = false
      break
  }
}

function prev() {
  if (!detail.value) return
  tocClickId.value = -1
  if (index.value <= 0) return
  goTo(index.value - 1)
}

function next() {
  if (!detail.value) return
  tocClickId.value = -1
  if (index.value >= detail.value.chapterCount - 1) return
  goTo(index.value + 1)
}

function backToLibrary() {
  saveProgress()
  router.push('/')
}

function onResize() {
  if (window.innerWidth >= 1180 && !sidebarOpen.value) sidebarOpen.value = true
}

let bodyObserver: ResizeObserver | null = null

// 正文高度会变：图片懒加载撑开、字号/行距调整、窗口缩放。
// 高度一变可滚动距离就变，进度必须重算，否则会停在旧百分比上。
watch(bodyEl, (el) => {
  bodyObserver?.disconnect()
  if (!el) return
  bodyObserver = new ResizeObserver(() => {
    applyRestore()
    syncScroll()
  })
  bodyObserver.observe(el)
})

onMounted(() => {
  boot()
  window.addEventListener('keydown', onKey)
  window.addEventListener('resize', onResize)
  document.addEventListener('fullscreenchange', onFullscreenChange)
})

onBeforeUnmount(() => {
  bodyObserver?.disconnect()
  bodyObserver = null
  // 「返回书架」已经存过一次的话不再重复发请求
  if (Date.now() - lastSave > 800) saveProgress()
  window.removeEventListener('keydown', onKey)
  window.removeEventListener('resize', onResize)
  document.removeEventListener('fullscreenchange', onFullscreenChange)
})
</script>

<template>
  <div
    class="reader-page r-scope fixed inset-0 flex flex-col overflow-hidden"
    :class="theme.dark && 'is-dark'"
    :style="cssVars"
  >
    <!-- 顶部阅读进度条 -->
    <div v-if="settings.showRuler" class="absolute inset-x-0 top-0 z-50 h-[2px] bg-transparent">
      <div
        class="h-full transition-[width] duration-200"
        :style="{ width: overall * 100 + '%', background: 'var(--c-accent)' }"
      />
    </div>

    <div class="relative flex min-h-0 flex-1">
      <!-- ---------------------------------------------------------- 侧栏 -->
      <!--
        收起只有一种手段：margin-left 0 ⇄ -302px。
        不要改用 translate 或 width 过渡：窄屏是 absolute、宽屏是 relative（1024 断点），
        一旦跨断点时切换属性，两个过渡不同步，侧栏会在拖拽窗口时先"弹出来"再滑走。
        宽度也固定 302px，避免收起时宽度归零把内容裁光。
      -->
      <div
        v-if="sidebarOpen"
        class="absolute inset-0 z-30 bg-black/45 backdrop-blur-[2px] lg:hidden"
        @click="sidebarOpen = false"
      />
      <aside
        class="absolute inset-y-0 left-0 z-40 w-[302px] shrink-0 overflow-hidden border-r transition-[margin] duration-300 ease-out lg:relative lg:z-0"
        :class="sidebarOpen ? 'ml-0' : '-ml-[302px]'"
        :style="{
          background: theme.dark ? 'color-mix(in srgb, var(--r-bg) 88%, #ffffff 4%)' : 'color-mix(in srgb, var(--r-bg) 82%, #ffffff 40%)',
          borderColor: 'var(--r-line)',
          color: 'var(--r-fg)',
        }"
      >
        <div class="flex h-full w-[302px] flex-col">
          <!-- 书信息 -->
          <div class="px-4 pt-4 pb-3">
            <div class="flex items-start gap-1.5">
              <div class="min-w-0 flex-1">
                <!-- 书名跟随正文字体：这里是"这本书"的身份，读者选了什么字体就该是什么字体 -->
                <h1
                  class="line-clamp-2 text-[14px] leading-snug"
                  :style="{ fontFamily: 'var(--r-font)' }"
                >
                  {{ detail?.title }}
                </h1>
                <p class="mt-1 truncate text-[11px]" :style="{ color: 'var(--c-muted)' }">
                  {{ detail?.author || '未知作者' }} · {{ detail?.chapterCount }} 章
                </p>
              </div>
              <AppButton
                variant="ghost"
                size="sm"
                square
                icon="i-lucide-panel-left-close"
                title="收起侧栏"
                class="-mt-1 -mr-1"
                @click="sidebarOpen = false"
              />
            </div>
            <div class="mt-3 flex items-center gap-2">
              <div
                class="h-[3px] flex-1 overflow-hidden rounded-full"
                :style="{ background: 'color-mix(in srgb, var(--r-fg) 12%, transparent)' }"
              >
                <div
                  class="h-full rounded-full transition-[width] duration-300"
                  :style="{ width: overall * 100 + '%', background: 'var(--c-accent)' }"
                />
              </div>
              <span class="mono-num text-[10px]" :style="{ color: 'var(--c-subtle)' }">
                {{ Math.round(overall * 100) }}%
              </span>
            </div>
          </div>

          <!-- 标签 -->
          <div class="px-3 pb-2">
            <Segmented
              :model-value="tab"
              :options="[
                { label: '目录', value: 'toc', icon: 'i-lucide-list-tree' },
                { label: '书签', value: 'bookmarks', icon: 'i-lucide-bookmark' },
              ]"
              compact
              @update:model-value="tab = $event as never"
            />
          </div>

          <div class="mx-3 border-t" :style="{ borderColor: 'var(--r-line)' }" />

          <!-- 列表 -->
          <div class="scroll-slim min-h-0 flex-1 overflow-y-auto px-2 py-2">
            <!-- 目录（EPUB 无内置目录时，退化为按书脊顺序的章节列表） -->
            <template v-if="tab === 'toc'">
              <template v-if="tocRows.length">
                <div
                  v-for="t in tocRows"
                  :key="t.id"
                  :data-toc="t.id"
                  class="toc-row"
                  :class="{ 'is-active': t.id === activeTocId }"
                  :data-depth="Math.min(t.depth, 3)"
                  :style="{ paddingLeft: TOC_PAD + t.depth * TOC_STEP + 'px' }"
                >
                  <button
                    v-if="t.children.length"
                    class="toc-toggle"
                    :aria-expanded="t.open"
                    :title="t.open ? '收起' : '展开'"
                    @click.stop="toggleToc(t.id)"
                  >
                    <UIcon
                      name="i-lucide-chevron-right"
                      class="size-3 transition-transform duration-150"
                      :class="t.open ? 'rotate-90' : ''"
                    />
                  </button>
                  <span v-else class="toc-toggle is-leaf" />

                  <button
                    class="toc-label"
                    :disabled="t.chapter < 0"
                    :title="t.title"
                    @click="t.chapter >= 0 && (tocClickId = t.id, goTo(t.chapter, t.anchor))"
                  >
                    {{ t.title || '（未命名）' }}
                  </button>
                </div>
              </template>

              <template v-else>
                <div class="px-3 pt-2 pb-1.5 text-[11px] leading-relaxed" :style="{ color: 'var(--c-subtle)' }">
                  此 EPUB 没有内嵌目录，以下按阅读顺序列出章节
                </div>
                <div
                  v-for="(c, i) in detail?.chapters || []"
                  :key="i"
                  class="toc-row"
                  :class="{ 'is-active': i === index }"
                  data-depth="0"
                  :style="{ paddingLeft: TOC_PAD + 'px' }"
                >
                  <span class="toc-num">{{ i + 1 }}</span>
                  <button class="toc-label" @click="goTo(i)">
                    {{ c.title || '第 ' + (i + 1) + ' 节' }}
                  </button>
                </div>
              </template>
            </template>

            <!-- 书签 -->
            <template v-else>
              <div
                v-if="!bookmarks.length"
                class="px-3 py-8 text-center text-[12px] leading-relaxed"
                :style="{ color: 'var(--c-subtle)' }"
              >
                还没有书签。<br />阅读时点击顶栏书签按钮，或按
                <kbd
                  class="rounded-[var(--radius-xs)] border px-1 py-0.5 text-[10px]"
                  :style="{ borderColor: 'var(--r-line)' }"
                >B</kbd>
                添加。
              </div>
              <div
                v-for="bm in bookmarks"
                :key="bm.id"
                class="group relative mb-1 rounded-[var(--radius-md)] px-2.5 py-2 text-left transition"
                :style="{ background: 'color-mix(in srgb, var(--r-fg) 5%, transparent)' }"
              >
                <button class="block w-full cursor-pointer text-left" @click="gotoBookmark(bm)">
                  <div class="flex items-center gap-1.5">
                    <UIcon name="i-lucide-bookmark" class="size-3 shrink-0" :style="{ color: 'var(--c-accent)' }" />
                    <span class="line-clamp-1 flex-1 text-[12px]">{{ bm.title }}</span>
                    <span class="mono-num text-[10px]" :style="{ color: 'var(--c-subtle)' }">
                      {{ Math.round(bm.percent * 100) }}%
                    </span>
                  </div>
                  <p
                    v-if="bm.snippet"
                    class="mt-1 line-clamp-2 text-[11px] leading-snug"
                    :style="{ color: 'var(--c-subtle)' }"
                  >
                    {{ bm.snippet }}
                  </p>
                  <p class="mt-1 text-[10px]" :style="{ color: 'var(--c-faint)' }">{{ formatDate(bm.createdAt) }}</p>
                </button>
                <button
                  class="bm-del hover-reveal absolute top-1.5 right-1.5 flex size-6 cursor-pointer items-center justify-center rounded-[var(--radius-sm)]"
                  title="删除书签"
                  @click.stop="removeBookmark(bm)"
                >
                  <UIcon name="i-lucide-x" class="size-3" />
                </button>
              </div>
            </template>
          </div>

          <div class="border-t px-2 py-2" :style="{ borderColor: 'var(--r-line)' }">
            <AppButton
              variant="ghost"
              size="sm"
              icon="i-lucide-arrow-left"
              class="w-full"
              @click="backToLibrary"
            >
              返回书架
            </AppButton>
          </div>
        </div>
      </aside>

      <!-- ---------------------------------------------------------- 正文 -->
      <div class="relative flex min-w-0 flex-1 flex-col">
        <!-- 顶栏 -->
        <header
          class="absolute inset-x-0 top-0 z-20 flex h-[52px] items-center gap-1 px-3 transition-colors duration-300"
          :style="{
            background: atTop
              ? 'transparent'
              : 'color-mix(in srgb, var(--r-bg) 86%, transparent)',
            backdropFilter: atTop ? 'none' : 'blur(10px)',
            borderBottom: atTop ? '1px solid transparent' : '1px solid var(--r-line)',
            color: 'var(--r-fg)',
          }"
        >
          <AppButton variant="ghost" square title="返回书架" @click="backToLibrary">
            <UIcon name="i-lucide-arrow-left" class="size-4" />
          </AppButton>
          <AppButton
            v-if="!sidebarOpen"
            variant="ghost"
            square
            title="展开侧栏"
            @click="sidebarOpen = true"
          >
            <UIcon name="i-lucide-panel-left" class="size-4" />
          </AppButton>

          <div class="ml-1 min-w-0 flex-1">
            <div class="flex items-baseline gap-1.5">
              <span
                class="hidden max-w-[38%] shrink-0 truncate text-[11px] sm:inline"
                :style="{ color: 'var(--c-muted)' }"
              >
                {{ detail?.title }}
              </span>
              <span class="hidden shrink-0 text-[11px]" :style="{ color: 'var(--c-faint)' }">·</span>
              <span class="truncate text-[13px]" :style="{ color: 'var(--c-fg-2)' }">
                {{ displayTitle }}
              </span>
              <span class="mono-num ml-auto shrink-0 pl-2 text-[11px]" :style="{ color: 'var(--c-subtle)' }">
                {{ Math.round(overall * 100) }}%
              </span>
            </div>
          </div>

          <AppButton variant="ghost" square title="添加书签（B）" @click="addBookmark">
            <UIcon name="i-lucide-bookmark-plus" class="size-4" />
          </AppButton>
          <AppButton
            variant="ghost"
            square
            :title="isFullscreen ? '退出全屏' : '全屏'"
            @click="toggleFullscreen"
          >
            <UIcon :name="isFullscreen ? 'i-lucide-shrink' : 'i-lucide-maximize-2'" class="size-4" />
          </AppButton>
          <AppButton
            variant="ghost"
            square
            title="阅读设置"
            :aria-pressed="settingsOpen"
            @click="settingsOpen = !settingsOpen"
          >
            <UIcon name="i-lucide-type" class="size-4" />
          </AppButton>
        </header>

        <!-- 滚动区 -->
        <div ref="scroller" class="scroll-slim min-h-0 flex-1 overflow-y-auto pt-[52px]" @scroll.passive="onScroll">
          <div v-if="booting" class="flex h-full items-center justify-center gap-2" :style="{ color: 'var(--c-subtle)' }">
            <UIcon name="i-lucide-loader-circle" class="spin-slow size-4" />
            <span class="text-[13px]">正在载入…</span>
          </div>

          <div v-else-if="fatal" class="mx-auto max-w-md px-6 py-24 text-center">
            <UIcon name="i-lucide-triangle-alert" class="mx-auto size-7" :style="{ color: 'var(--c-faint)' }" />
            <p class="mt-3 text-[13px] leading-relaxed">{{ fatal }}</p>
            <AppButton variant="default" size="sm" class="mx-auto mt-4" @click="backToLibrary">
              返回书架
            </AppButton>
          </div>

          <div v-else class="reader-inner">
            <h1 v-if="settings.chapterTitle" class="reader-chapter-title">{{ displayTitle }}</h1>

            <div v-if="chapterError" class="py-16 text-center text-[13px] opacity-70">
              {{ chapterError }}
              <AppButton variant="default" size="sm" class="mx-auto mt-3" @click="goTo(index)">重试</AppButton>
            </div>

            <div v-else ref="bodyEl" class="reader-body">
              <template v-for="(b, i) in blocks" :key="i">
                <hr v-if="b.t === 'hr'" class="blk blk-hr" :data-a="b.a" />
                <figure v-else-if="b.t === 'img'" class="blk blk-img" :data-a="b.a">
                  <img
                    :src="assetUrl(b.src)"
                    :alt="b.x || '插图'"
                    loading="lazy"
                    decoding="async"
                    @click="openImage(b.src)"
                  />
                  <figcaption v-if="b.x">{{ b.x }}</figcaption>
                </figure>
                <div v-else class="blk" :class="'blk-' + b.t" :data-a="b.a">{{ b.x }}</div>
              </template>
            </div>

            <div
              class="mt-14 flex items-center justify-between gap-3 border-t pt-5 pb-2"
              :style="{ borderColor: 'var(--r-line)' }"
            >
              <AppButton
                variant="default"
                size="sm"
                icon="i-lucide-chevron-left"
                :disabled="index <= 0"
                @click="prev"
              >
                上一章
              </AppButton>
              <span class="mono-num text-[11px]" :style="{ color: 'var(--c-subtle)' }">
                {{ index + 1 }} / {{ detail?.chapterCount }}
              </span>
              <AppButton
                variant="default"
                size="sm"
                trailing="i-lucide-chevron-right"
                :disabled="index >= (detail?.chapterCount || 1) - 1"
                @click="next"
              >
                下一章
              </AppButton>
            </div>
          </div>
        </div>

        <!-- 加载遮罩（切章） -->
        <div
          v-if="loadingChapter && !booting"
          class="pointer-events-none absolute inset-x-0 top-[52px] z-10 flex justify-center pt-2"
        >
          <span
            class="flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[11px] shadow-sm"
            :style="{
              background: 'color-mix(in srgb, var(--r-bg) 92%, var(--r-fg))',
              color: 'var(--c-muted)',
            }"
          >
            <UIcon name="i-lucide-loader-circle" class="spin-slow size-3" />
            载入中
          </span>
        </div>

        <!-- 设置抽屉 -->
        <transition enter-active-class="transition duration-200 ease-out" enter-from-class="translate-x-6 opacity-0" leave-active-class="transition duration-150 ease-in" leave-to-class="translate-x-6 opacity-0">
          <div
            v-if="settingsOpen"
            class="panel absolute top-[56px] right-3 bottom-3 z-30 flex w-[338px] max-w-[calc(100vw-24px)] flex-col overflow-hidden"
          >
            <div
              class="flex items-center justify-between gap-2 border-b px-4 py-2.5"
              :style="{ borderColor: 'var(--c-line)' }"
            >
              <div class="flex items-center gap-1.5 text-[13px] font-semibold" :style="{ color: 'var(--c-fg)' }">
                <UIcon name="i-lucide-sliders-horizontal" class="size-3.5" />
                阅读设置
              </div>
              <div class="flex items-center gap-1.5">
                <span class="hidden text-[11px] sm:inline" :style="{ color: 'var(--c-subtle)' }">自动保存</span>
                <AppButton
                  variant="ghost"
                  size="sm"
                  square
                  icon="i-lucide-x"
                  title="关闭"
                  @click="settingsOpen = false"
                />
              </div>
            </div>
            <div class="scroll-slim flex-1 overflow-y-auto px-4 py-3">
              <TypographyPanel />
              <p
                class="mt-3 border-t pt-2.5 text-[11px] leading-relaxed"
                :style="{ borderColor: 'var(--c-line)', color: 'var(--c-faint)' }"
              >
                当前字体：{{ fontOf(settings.fontFamily).name }} · 设置仅保存在本浏览器，不同设备各自独立。
              </p>
            </div>
          </div>
        </transition>
      </div>
    </div>

    <!-- 图片放大：点击图片打开，点任意处或 Esc 关闭 -->
    <teleport to="body">
      <div
        v-if="lightbox"
        class="fixed inset-0 z-[95] flex cursor-zoom-out items-center justify-center bg-black/88 p-4 backdrop-blur-sm"
        @click="closeImage"
      >
        <img
          :src="lightbox"
          class="max-h-full max-w-full rounded object-contain shadow-[0_30px_80px_-30px_rgba(0,0,0,.8)]"
          alt=""
        />
        <button
          class="absolute top-4 right-4 flex size-9 cursor-pointer items-center justify-center rounded-full bg-white/12 text-white/85 transition hover:bg-white/20"
          title="关闭"
          @click.stop="closeImage"
        >
          <UIcon name="i-lucide-x" class="size-4" />
        </button>
      </div>
    </teleport>
  </div>
</template>
