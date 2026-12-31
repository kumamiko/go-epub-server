<script setup lang="ts">
import { shallowRef, computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { useToast } from '../lib/toast'
import { api, formatDate, type BookDetail, type Bookmark, type ChapterContent, type TocItem } from '../lib/api'
import { planTitle } from '../lib/headings'
import { onBookClick, prepareFonts, styleBook } from '../lib/original'
import { settings } from '../lib/settings'
import { fontOf, readerVars, themeOf } from '../lib/theme'
import { measureColumns, pageAt, pageFraction, readingPoint, wheelGesture } from '../lib/pages'
import ImageViewer from '../components/ImageViewer.vue'
import TypographyPanel from '../components/TypographyPanel.vue'
import Segmented from '../components/Segmented.vue'
import AppButton from '../components/AppButton.vue'

const route = useRoute()
const router = useRouter()
const toast = useToast()

const bookId = Number(route.params.id)

const detail = shallowRef<BookDetail | null>(null)
const chapter = shallowRef<ChapterContent | null>(null)
const index = ref(0)
const fatal = ref('')
const chapterError = ref('')
const loadingChapter = ref(false)
const booting = ref(true)
const sidebarOpen = ref(window.innerWidth >= 1180)
const tab = ref<'toc' | 'bookmarks'>('toc')
// 目录锚点只用于跳转和工具栏，不改变正文顺序。
const sectionAnchor = ref('')
const settingsOpen = ref(false)
const bookmarks = ref<Bookmark[]>([])
const scroller = ref<HTMLElement | null>(null)
const bodyEl = ref<HTMLElement | null>(null)
const scrollFrac = ref(0)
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
const tocIndex = computed(() => new Map(tocAll.value.map((n) => [n.id, n])))
function revealTocAncestors(id: number) {
  if (id < 0) return
  const byId = tocIndex.value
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

// ------------------------------- 标题、目录筛选
const tocQuery = ref('')
const visibleRows = computed(() => {
  const q = tocQuery.value.trim().toLowerCase()
  return q
    ? tocAll.value.filter((n) => n.title.toLowerCase().includes(q)).map((n) => ({ ...n, open: true }))
    : tocRows.value
})
const titlePlan = computed(() =>
  planTitle(
    chapter.value?.blocks ?? [],
    chapter.value?.generated ? '' : chapter.value?.title || '',
    detail.value?.title || '',
    settings.chapterTitle,
    tocAll.value.filter((row) => row.chapter === index.value),
  ),
)
const displayTitle = computed(() => {
  const section =
    sectionAnchor.value && tocAll.value.find((n) => n.chapter === index.value && n.anchor === sectionAnchor.value)
  return (
    (section && section.title) || titlePlan.value.heading || chapter.value?.title || `第 ${index.value + 1} 节`
  )
})

const original = ref(false)
const frame = shallowRef<HTMLIFrameElement | null>(null)
const staged = shallowRef<{ seq: number; content: ChapterContent } | null>(null)
const layers = computed(() => {
  const current = chapter.value?.original ? [{ seq: renderKey.value, content: chapter.value }] : []
  return staged.value ? [...current, staged.value] : current
})
const renderKey = ref(0)
const ready = ref(false)
const lightbox = ref('')
const footnoteReturn = ref<{ idx: number; offset: number } | null>(null)
const modeKey = `go-epub:layout:${bookId}`
try {
  original.value = localStorage.getItem(modeKey) === 'original'
} catch {
  /* private mode */
}
const steps = [
  { label: '简洁', value: 'plain' },
  { label: '原书', value: 'original' },
]
let desired: { idx: number; anchor?: string; offset: number } = { idx: 0, offset: 0 }
let activeRequest: AbortController | undefined
let ticket = 0
let disposed = false
let position: number | null = null
let restoreAnchor = ''
let observer: ResizeObserver | undefined
let raf = 0
let frameEvents: AbortController | undefined

async function boot() {
  try {
    const b = await api.getBook(bookId)
    if (disposed) return
    detail.value = b
    if (!b.available) {
      fatal.value = `找不到 EPUB 文件：${b.path}`
      return
    }
    await goTo(Math.min(Math.max(b.chapter, 0), b.chapterCount - 1), undefined, b.openedAt ? b.offset : 0)
    if (!disposed) loadBookmarks()
  } catch (e) {
    fatal.value = e instanceof Error ? e.message : String(e)
  } finally {
    booting.value = false
  }
}

function clearListeners() {
  observer?.disconnect()
  frameEvents?.abort()
  cancelAnimationFrame(layoutRaf)
  layoutRaf = 0
  cancelAnimationFrame(raf)
  raf = 0
}

async function goTo(idx: number, anchor?: string, offset = 0) {
  if (!detail.value || idx < 0 || idx >= detail.value.chapterCount || disposed) return
  const seq = ++ticket
  activeRequest?.abort()
  staged.value = null
  activeRequest = new AbortController()
  desired = { idx, anchor, offset }
  chapterError.value = ''
  loadingChapter.value = true
  if (window.innerWidth < 1024) sidebarOpen.value = false
  settingsOpen.value = false
  try {
    const c = await api.chapter(bookId, idx, original.value, activeRequest.signal)
    if (seq !== ticket || disposed) return
    if (c.original) staged.value = { seq, content: c }
    else await commitChapter(seq, c, null)
  } catch (e) {
    if (seq !== ticket || disposed) return
    chapterError.value = e instanceof Error ? e.message : String(e)
    clearListeners()
    ready.value = false
    chapter.value = null
    frame.value = null
    loadingChapter.value = false
  }
}

function setMode(mode: string | number) {
  const value = mode === 'original'
  if (value === original.value || !detail.value) return
  syncScroll()
  const el = surface()
  const fits = fitsViewport(el)
  const dest =
    ready.value && !loadingChapter.value
      ? { idx: index.value, offset: fits ? 0 : scrollFrac.value, anchor: restoreAnchor || undefined }
      : desired
  original.value = value
  try {
    localStorage.setItem(modeKey, value ? 'original' : 'plain')
  } catch {
    /* private mode */
  }
  goTo(dest.idx, dest.anchor, dest.offset)
}
function openSection(i: number, anchor?: string, following = false, offset = 0) {
  if (!following) footnoteReturn.value = null
  tocClickId.value = -1
  if (ready.value && index.value === i && !loadingChapter.value) {
    sectionAnchor.value = anchor || ''
    desired = { idx: i, anchor, offset }
    position = offset
    restoreAnchor = anchor || ''
    if (window.innerWidth < 1024) sidebarOpen.value = false
    applyRestore()
    syncScroll()
    return
  }
  goTo(i, anchor, offset)
}
function followLink(i: number, anchor: string) {
  syncScroll()
  footnoteReturn.value = { idx: index.value, offset: scrollFrac.value }
  openSection(i, anchor, true)
}
function returnFromNote() {
  const back = footnoteReturn.value
  footnoteReturn.value = null
  if (back) openSection(back.idx, undefined, false, back.offset)
}
// 同时只保留可读的一章和正在排版的一章。新 iframe 不参与交互，排好后直接换层。
async function commitChapter(seq: number, content: ChapterContent, node: HTMLIFrameElement | null) {
  if (seq !== ticket || disposed) return
  clearListeners()
  ready.value = false
  columns = null
  sectionAnchor.value = desired.anchor || ''
  index.value = desired.idx
  chapter.value = content
  frame.value = node
  renderKey.value = seq
  staged.value = null
  booting.value = false
  await nextTick()
  if (disposed || seq !== ticket) return

  const doc = node?.contentDocument
  if (doc) {
    styleBook(doc, settings)
    frameEvents = new AbortController()
    const { signal } = frameEvents
    doc.addEventListener('click', (ev) => onBookClick(ev, followLink, (url) => (lightbox.value = url)), { signal })
    doc.addEventListener('keydown', onKey, { signal })
    doc.addEventListener('scroll', onScroll, { passive: true, signal })
    doc.body.addEventListener('scroll', onScroll, { passive: true, signal })
    doc.addEventListener('wheel', onWheel, { passive: false, signal })
    doc.addEventListener('touchstart', touchStart, { passive: true, signal })
    doc.addEventListener('touchend', touchEnd, { passive: true, signal })
    doc.addEventListener('pointerdown', cancelRestore, { passive: true, signal })
    doc.addEventListener('load', queueLayout, { capture: true, signal })
    doc.addEventListener('toggle', queueLayout, { capture: true, signal })
    doc.addEventListener('error', queueLayout, { capture: true, signal })
    doc.fonts.addEventListener('loadingdone', queueLayout, { signal })
  }
  ready.value = true
  loadingChapter.value = false
  position = desired.offset
  restoreAnchor = desired.anchor || ''
  observer = new ResizeObserver(() => {
    if (doc) styleBook(doc, settings)
    realign()
  })
  for (const el of [node, doc?.body, bodyEl.value, scroller.value]) {
    if (el) observer.observe(el)
  }
  realign()
  scrollActiveIntoView()
}

async function onFrameLoad(e: Event, seq: number) {
  const node = e.target as HTMLIFrameElement
  const doc = node.contentDocument
  const pending = staged.value
  if (
    disposed ||
    !pending ||
    seq !== pending.seq ||
    seq !== ticket ||
    !doc?.body ||
    !doc.head.querySelector('meta[http-equiv]')
  )
    return
  try {
    prepareFonts(doc)
    styleBook(doc, settings)
    // 先触发布局才会开始加载实际使用的字体。慢字体不能一直挡住正文。
    void doc.body.offsetWidth
    // 只等待首屏附近的少量插图，图册其余部分继续懒加载。
    const assets: Promise<unknown>[] = [doc.fonts.ready]
    for (let i = 0; i < Math.min(3, doc.images.length); i++) {
      const image = doc.images[i]
      const bounds = image.getBoundingClientRect()
      if (
        bounds.left >= node.clientWidth ||
        bounds.top >= node.clientHeight ||
        bounds.right < 0 ||
        bounds.bottom < 0
      )
        continue
      if (!image.complete) image.loading = 'eager'
      assets.push(image.decode())
    }
    let timeout = 0
    await Promise.race([
      Promise.allSettled(assets),
      new Promise((resolve) => {
        timeout = window.setTimeout(resolve, 450)
      }),
    ])
    clearTimeout(timeout)
    if (staged.value !== pending || !node.isConnected) return
    await commitChapter(seq, pending.content, node)
  } catch {
    if (disposed || seq !== ticket) return
    clearListeners()
    staged.value = null
    chapter.value = null
    frame.value = null
    ready.value = false
    chapterError.value = '无法显示原书排版，请切换简洁模式。'
    loadingChapter.value = false
  }
}

// ------------------------------- 位置还原、进度
const flow = ref<HTMLElement | null>(null)
const pageNo = ref(0)
const pageCount = ref(1)
let columns: ReturnType<typeof measureColumns> | null = null
let layoutRaf = 0
function surface(paged = settings.paged) {
  const doc = frame.value?.contentDocument
  return (paged ? doc?.body || flow.value : doc?.scrollingElement || scroller.value) as HTMLElement | null
}
function fitsViewport(el: HTMLElement | null) {
  return el && el.scrollHeight <= el.clientHeight + 1 && el.scrollWidth <= el.clientWidth + 1
}
function horizontal(el: HTMLElement) {
  return !!frame.value && el.scrollWidth > el.clientWidth + 1 && el.scrollHeight <= el.clientHeight + 1
}
function cancelRestore() {
  position = null
  restoreAnchor = ''
}
function blockAtAnchor(el: HTMLElement, anchor: string) {
  const matched = el.querySelector<HTMLElement>(`[data-a="${CSS.escape(anchor)}"]`)
  if (matched) return matched
  const i = chapter.value?.blocks.findIndex((b) => b.aliases?.includes(anchor)) ?? -1
  return i < 0 ? null : el.querySelector('.reader-body')?.children.item(i)
}
function applyRestore(mark?: Range | null) {
  const el = surface()
  if (!ready.value || !el) return
  const doc = frame.value?.contentDocument
  const target =
    mark && el.contains(mark.startContainer)
      ? mark
      : !restoreAnchor
        ? null
        : doc
          ? doc.getElementById(restoreAnchor) || doc.getElementsByName(restoreAnchor)[0]
          : blockAtAnchor(el, restoreAnchor)
  if (columns) {
    const page = target ? columns.locate(target) : pageAt(position ?? scrollFrac.value, columns.count)
    pageNo.value = columns.write(page)
    return
  }
  const h = horizontal(el)
  if (target) {
    if (h) {
      const r = target.getBoundingClientRect()
      el.scrollLeft += r.right - el.clientWidth + 22
    } else el.scrollTop += target.getBoundingClientRect().top - (doc ? 0 : el.getBoundingClientRect().top) - 22
    return
  }
  if (position === null) return
  const max = h ? el.scrollWidth - el.clientWidth : el.scrollHeight - el.clientHeight
  const v = Math.round(position * Math.max(0, max))
  if (h) {
    el.scrollLeft = -v
    if (v && !el.scrollLeft) el.scrollLeft = v
  } else el.scrollTop = v
}
function syncScroll() {
  const el = surface()
  if (!ready.value || !el) return
  if (columns) {
    pageNo.value = columns.read()
    scrollFrac.value = pageFraction(pageNo.value, columns.count)
    return
  }
  const h = horizontal(el)
  const max = h ? el.scrollWidth - el.clientWidth : el.scrollHeight - el.clientHeight
  const pos = h ? Math.abs(el.scrollLeft) : el.scrollTop
  scrollFrac.value = max <= 1 || pos >= max - 2 ? 1 : Math.min(1, Math.max(0, pos / max))
}

function realign(mark?: Range | null) {
  const el = surface()
  if (!ready.value || !el) return
  columns = settings.paged ? measureColumns(el) : null
  pageCount.value = columns?.count ?? 1
  applyRestore(mark)
  syncScroll()
}

function queueLayout() {
  if (layoutRaf) return
  layoutRaf = requestAnimationFrame(() => {
    layoutRaf = 0
    realign()
  })
}
watch([cssVars, () => settings.paged, () => settings.chapterTitle], () => {
  if (!ready.value) return
  const current = surface(!!columns)
  const seq = renderKey.value
  const mark = current && !restoreAnchor ? readingPoint(current) : null
  if (!restoreAnchor) position = fitsViewport(current) ? 0 : scrollFrac.value
  const doc = frame.value?.contentDocument
  if (doc) styleBook(doc, settings)
  nextTick(() => {
    if (seq !== renderKey.value || disposed) return
    realign(mark)
    if (mark) position = scrollFrac.value
  })
})
function onScroll() {
  if (!raf)
    raf = requestAnimationFrame(() => {
      raf = 0
      syncScroll()
    })
}
function jumpPage(page: number) {
  if (!ready.value || !columns || loadingChapter.value) return
  cancelRestore()
  pageNo.value = columns.write(page)
  scrollFrac.value = pageFraction(pageNo.value, columns.count)
}
function turn(step: number) {
  if (!columns || !ready.value || loadingChapter.value) return
  const dest = pageNo.value + step
  if (dest < 0) {
    if (index.value > 0) openSection(index.value - 1, undefined, false, 1)
  } else if (dest >= pageCount.value) next()
  else jumpPage(dest)
}

const wheelStep = wheelGesture()
function onWheel(e: WheelEvent) {
  if (e.ctrlKey || e.metaKey || e.defaultPrevented || lightbox.value || settingsOpen.value) return
  if (!settings.paged) {
    cancelRestore()
    const el = surface()
    // 鼠标停在原书两侧的留白时，滚轮也能滚动正文。
    if (el && frame.value && e.currentTarget !== el.ownerDocument && !horizontal(el)) {
      e.preventDefault()
      el.scrollTop += e.deltaY * (e.deltaMode === 1 ? 30 : e.deltaMode === 2 ? el.clientHeight : 1)
    }
    return
  }
  e.preventDefault()
  const delta = Math.abs(e.deltaY) >= Math.abs(e.deltaX) ? e.deltaY : e.deltaX
  const distance = delta * (e.deltaMode === 1 ? 36 : e.deltaMode === 2 ? 100 : 1)
  const step = wheelStep(distance, performance.now())
  if (step) turn(step)
}
let swipe: { x: number; y: number } | null = null
function touchStart(e: TouchEvent) {
  swipe = settings.paged && e.touches.length === 1 ? { x: e.touches[0].clientX, y: e.touches[0].clientY } : null
  if (!settings.paged) cancelRestore()
}
function touchEnd(e: TouchEvent) {
  const origin = swipe
  swipe = null
  if (
    !origin ||
    !settings.paged ||
    lightbox.value ||
    settingsOpen.value ||
    e.touches.length ||
    !e.changedTouches.length ||
    (window.visualViewport?.scale ?? 1) > 1
  )
    return
  const dx = e.changedTouches[0].clientX - origin.x
  const dy = e.changedTouches[0].clientY - origin.y
  if (
    Math.abs(dx) >= 48 &&
    Math.abs(dx) > Math.abs(dy) * 1.5 &&
    surface()?.ownerDocument.getSelection()?.isCollapsed !== false
  )
    turn(dx < 0 ? 1 : -1)
}
function currentPayload() {
  return {
    chapter: index.value,
    offset: scrollFrac.value,
    percent: overall.value,
    title: displayTitle.value,
    finished: overall.value >= 1,
  }
}
let saved = ''
let saving: Promise<void> | undefined
async function saveProgress(leaving = false) {
  if (!detail.value || !chapter.value || !ready.value || fatal.value || chapterError.value) return saving
  syncScroll()
  const p = currentPayload()
  const key = JSON.stringify(p)
  if (saved === key) return saving
  saved = key
  if (leaving && navigator.sendBeacon) {
    const payload = new Blob([key], { type: 'application/json' })
    if (navigator.sendBeacon(`/api/books/${bookId}/progress`, payload)) return
  }
  // 串行写入，旧进度不会晚于新进度返回。
  saving = (saving || Promise.resolve()).then(async () => {
    try {
      await api.saveProgress(bookId, p)
    } catch {
      if (saved === key) saved = ''
      toast.add({ title: '未能同步阅读位置', description: '请检查服务连接。', color: 'error' })
    }
  })
  return saving
}
function onHide() {
  if (document.hidden) saveProgress(true)
}
function onPageHide() {
  saveProgress(true)
}

async function loadBookmarks() {
  try {
    bookmarks.value = (await api.listBookmarks(bookId)).bookmarks
  } catch {
    toast.add({ title: '书签读取失败', color: 'error' })
  }
}
function visibleSnippet() {
  const doc = frame.value?.contentDocument
  const el = surface()
  if (!el) return ''
  if (columns) {
    const point = readingPoint(el)
    if (!point) return ''
    const node = point.startContainer
    const text =
      node.textContent?.slice(point.startOffset < 48 ? 0 : point.startOffset) ||
      node.parentElement?.textContent ||
      ''
    return text.replace(/\s+/g, ' ').trim().slice(0, 90)
  }
  const nodes = el.querySelectorAll<HTMLElement>(
    doc ? 'p,h1,h2,h3,h4,li,figcaption,blockquote,tr' : '.reader-body .blk',
  )
  const line = (doc ? 0 : el.getBoundingClientRect().top) + 34
  let lo = 0,
    hi = nodes.length - 1
  if (!doc) {
    while (lo < hi) {
      const middle = (lo + hi) >>> 1
      if (nodes[middle].getBoundingClientRect().bottom > line) hi = middle
      else lo = middle + 1
    }
  }
  for (let i = lo; i < nodes.length; i++) {
    const n = nodes[i]
    if (n.getBoundingClientRect().bottom > line && n.textContent?.trim())
      return n.textContent.replace(/\s+/g, ' ').trim().slice(0, 90)
  }
  return ''
}

async function addBookmark() {
  if (!chapter.value || !detail.value || !ready.value) return
  syncScroll()
  const p = currentPayload()
  try {
    const bm = await api.addBookmark(bookId, {
      chapter: index.value,
      offset: p.offset,
      percent: p.percent,
      title: displayTitle.value,
      snippet: visibleSnippet(),
    })
    bookmarks.value = [...bookmarks.value, bm].sort((a, b) => a.chapter - b.chapter || a.offset - b.offset)
    tab.value = 'bookmarks'
    sidebarOpen.value = true
    toast.add({
      title: '已添加书签',
      description: `${Math.round(p.percent * 100)}% · ${bm.title}`,
      icon: 'i-lucide-bookmark',
    })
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
  openSection(bm.chapter, undefined, false, bm.offset)
}

// ---------------------------------------------------------------- 图片

// 图片走资源接口按需取，正文 JSON 里只放压缩包内路径
function assetUrl(src?: string): string {
  if (!src) return ''
  return `/api/books/${bookId}/asset?v=${detail.value?.revision || detail.value?.mtime}&path=${encodeURIComponent(src)}`
}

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
  if (e.defaultPrevented || e.isComposing || e.ctrlKey || e.metaKey || e.altKey) return
  if (e.key === 'Escape') {
    if (lightbox.value) closeImage()
    else if (settingsOpen.value) settingsOpen.value = false
    else if (sidebarOpen.value) sidebarOpen.value = false
    return
  }
  const target = e.target as HTMLElement
  if (
    lightbox.value ||
    settingsOpen.value ||
    target?.isContentEditable ||
    /input|textarea|select/i.test(target?.tagName)
  )
    return
  if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
    e.preventDefault()
    if (settings.paged && !e.shiftKey) turn(e.key === 'ArrowLeft' ? -1 : 1)
    else if (e.key === 'ArrowLeft') prev()
    else next()
    return
  }
  if (e.key.toLowerCase() === 'b' && !e.repeat) {
    e.preventDefault()
    addBookmark()
  }
  if (
    ['PageDown', 'PageUp', 'Home', 'End', ' ', 'ArrowUp', 'ArrowDown'].includes(e.key) &&
    !(e.key === ' ' && /button/i.test(target?.tagName))
  ) {
    if (settings.paged) {
      e.preventDefault()
      if (e.key === 'Home') jumpPage(0)
      else if (e.key === 'End') jumpPage(pageCount.value - 1)
      else turn(e.key.endsWith('Up') || (e.key === ' ' && e.shiftKey) ? -1 : 1)
      return
    }
    cancelRestore()
    const el = surface()
    if (!el || horizontal(el)) return
    e.preventDefault()
    if (e.key === 'Home') el.scrollTop = 0
    else if (e.key === 'End') el.scrollTop = el.scrollHeight
    else
      el.scrollBy({
        top:
          (e.key.startsWith('Arrow') ? 52 : el.clientHeight * 0.88) *
          (e.key.endsWith('Up') || e.shiftKey ? -1 : 1),
      })
  }
}
function prev() {
  if (desired.idx > 0) openSection(desired.idx - 1)
}
function next() {
  if (detail.value && desired.idx < detail.value.chapterCount - 1) openSection(desired.idx + 1)
}
function backToLibrary() {
  router.push('/')
}
let narrow = window.innerWidth < 1024
function onResize() {
  const nowNarrow = window.innerWidth < 1024
  if (nowNarrow && !narrow) sidebarOpen.value = false
  narrow = nowNarrow
  realign()
}
watch([sidebarOpen, tab], () => {
  if (sidebarOpen.value) scrollActiveIntoView()
})
onMounted(() => {
  boot()
  window.addEventListener('keydown', onKey)
  window.addEventListener('resize', onResize)
  window.addEventListener('pagehide', onPageHide)
  document.addEventListener('visibilitychange', onHide)
  document.addEventListener('fullscreenchange', onFullscreenChange)
})
onBeforeRouteLeave(async () => {
  await saveProgress()
})
onBeforeUnmount(() => {
  saveProgress()
  disposed = true
  activeRequest?.abort()
  clearListeners()
  window.removeEventListener('keydown', onKey)
  window.removeEventListener('resize', onResize)
  window.removeEventListener('pagehide', onPageHide)
  document.removeEventListener('visibilitychange', onHide)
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
        class="h-full transition-transform duration-150"
        :style="{
          width: '100%',
          transformOrigin: 'left',
          transform: `scaleX(${overall})`,
          background: 'var(--c-accent)',
        }"
      />
    </div>

    <div class="relative flex min-h-0 flex-1">
      <!-- ---------------------------------------------------------- 侧栏 -->
      <div
        v-if="sidebarOpen"
        class="absolute inset-0 z-30 bg-black/45 backdrop-blur-[2px] lg:hidden"
        @click="sidebarOpen = false"
      />
      <aside
        v-if="sidebarOpen"
        class="absolute inset-y-0 left-0 z-40 w-[302px] max-w-[90vw] shrink-0 overflow-hidden border-r lg:relative lg:z-0"
        :style="{
          background: theme.dark
            ? 'color-mix(in srgb, var(--r-bg) 88%, #ffffff 4%)'
            : 'color-mix(in srgb, var(--r-bg) 82%, #ffffff 40%)',
          borderColor: 'var(--r-line)',
          color: 'var(--r-fg)',
        }"
      >
        <div class="flex h-full w-full flex-col">
          <!-- 书信息 -->
          <div class="px-4 pt-4 pb-3">
            <div class="flex items-start gap-1.5">
              <div class="min-w-0 flex-1">
                <!-- 书名跟随正文字体：这里是"这本书"的身份，读者选了什么字体就该是什么字体 -->
                <h1
                  class="line-clamp-2 text-[17px] font-semibold leading-snug"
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
                  :style="{
                    width: '100%',
                    transformOrigin: 'left',
                    transform: `scaleX(${overall})`,
                    background: 'var(--c-accent)',
                  }"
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

          <div v-if="tab === 'toc' && tocAll.length > 6" class="mx-3 mt-3">
            <label class="input" style="height: 32px">
              <UIcon name="i-lucide-search" class="size-3.5 opacity-60" />
              <input type="search" aria-label="搜索目录" placeholder="搜索目录" v-model="tocQuery" />
            </label>
          </div>
          <!-- 列表 -->
          <div class="scroll-slim min-h-0 flex-1 overflow-y-auto px-2 py-2">
            <!-- 目录（EPUB 无内置目录时，退化为按书脊顺序的章节列表） -->
            <template v-if="tab === 'toc'">
              <template v-if="tocRows.length">
                <p v-if="!visibleRows.length" class="p-4 text-center text-xs opacity-70">没有匹配的章节</p>
                <div
                  v-for="t in visibleRows"
                  v-memo="[t.id, t.open, t.id === activeTocId, tocQuery]"
                  :key="t.id"
                  :data-toc="t.id"
                  class="toc-row"
                  :class="{ 'is-active': t.id === activeTocId }"
                  :data-depth="Math.min(t.depth, 3)"
                  :style="{ paddingLeft: TOC_PAD + t.depth * TOC_STEP + 'px' }"
                >
                  <button
                    v-if="t.children.length && !tocQuery"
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
                    @click="t.chapter >= 0 && (openSection(t.chapter, t.anchor), (tocClickId = t.id))"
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
                  <button class="toc-label" @click="openSection(i)">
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
                  >B</kbd
                >
                添加。
              </div>
              <div
                v-for="bm in bookmarks"
                :key="bm.id"
                class="group relative mb-1 rounded-[var(--radius-md)] px-2.5 py-2 text-left transition"
                :style="{ background: 'color-mix(in srgb, var(--r-fg) 5%, transparent)' }"
              >
                <button class="block w-full cursor-pointer text-left" @click="gotoBookmark(bm)">
                  <div class="flex items-start gap-1.5 pr-7">
                    <UIcon
                      name="i-lucide-bookmark"
                      class="mt-[2px] size-3 shrink-0"
                      :style="{ color: 'var(--c-accent)' }"
                    />
                    <span class="line-clamp-1 flex-1 text-[12px]">{{ bm.title }}</span>
                  </div>
                  <p
                    v-if="bm.snippet"
                    class="mt-1 line-clamp-2 text-[11px] leading-snug"
                    :style="{ color: 'var(--c-subtle)' }"
                  >
                    {{ bm.snippet }}
                  </p>
                  <div class="mt-1 flex items-baseline justify-between gap-2">
                    <span class="text-[10px]" :style="{ color: 'var(--c-faint)' }">
                      {{ formatDate(bm.createdAt) }}
                    </span>
                    <span class="mono-num shrink-0 text-[10px]" :style="{ color: 'var(--c-subtle)' }">
                      {{ Math.round(bm.percent * 100) }}%
                    </span>
                  </div>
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
            <AppButton variant="ghost" size="sm" icon="i-lucide-arrow-left" class="w-full" @click="backToLibrary">
              返回书架
            </AppButton>
          </div>
        </div>
      </aside>

      <!-- 阅读区 -->
      <div class="relative flex min-h-0 min-w-0 flex-1 flex-col">
        <header class="read-bar">
          <AppButton variant="ghost" square icon="i-lucide-arrow-left" title="返回书架" @click="backToLibrary" />
          <AppButton
            variant="ghost"
            square
            icon="i-lucide-panel-left"
            :aria-pressed="sidebarOpen"
            title="显示或隐藏目录"
            @click="sidebarOpen = !sidebarOpen"
          />
          <div class="mr-auto ml-2 min-w-0 flex-1 truncate text-[13px]">
            <span v-if="!sidebarOpen" class="hidden opacity-60 lg:inline">{{ detail?.title }}　/　</span>
            <span v-if="chapter" class="font-medium">{{ displayTitle }}</span>
          </div>
          <div class="hidden sm:block">
            <Segmented
              :model-value="original ? 'original' : 'plain'"
              :options="steps"
              compact
              @update:model-value="setMode"
            />
          </div>
          <AppButton
            variant="subtle"
            size="sm"
            class="sm:hidden"
            :title="original ? '切换至简洁模式' : '切换至原书排版'"
            @click="setMode(original ? 'plain' : 'original')"
          >
            {{ original ? '原书' : '简洁' }}
          </AppButton>
          <span class="mx-2 hidden h-5 w-px bg-[var(--r-line)] sm:block" />
          <AppButton
            variant="ghost"
            square
            icon="i-lucide-bookmark-plus"
            title="添加书签（B）"
            :disabled="!ready"
            @click="addBookmark"
          />
          <AppButton
            variant="ghost"
            square
            class="hidden sm:inline-flex"
            :icon="isFullscreen ? 'i-lucide-shrink' : 'i-lucide-maximize-2'"
            title="切换全屏"
            @click="toggleFullscreen"
          />
          <AppButton
            variant="ghost"
            square
            icon="i-lucide-settings-2"
            title="阅读设置"
            :aria-pressed="settingsOpen"
            @click="settingsOpen = !settingsOpen"
          />
        </header>
        <div
          v-if="fatal || chapterError"
          role="alert"
          class="mx-auto flex max-w-md flex-1 flex-col items-center justify-center gap-4 px-6 text-center"
        >
          <UIcon name="i-lucide-triangle-alert" class="size-7 opacity-60" />
          <p class="break-all">{{ fatal || chapterError }}</p>
          <div class="flex gap-2">
            <AppButton size="sm" @click="backToLibrary">返回书架</AppButton>
            <AppButton v-if="!fatal" size="sm" @click="goTo(desired.idx, desired.anchor, desired.offset)"
              >重试</AppButton
            >
            <AppButton v-if="original && !fatal" size="sm" variant="primary" @click="setMode('plain')"
              >使用简洁模式</AppButton
            >
          </div>
        </div>
        <div
          v-else
          class="reading-stage"
          :aria-busy="booting || loadingChapter"
          @wheel="onWheel"
          @touchstart.passive="touchStart"
          @touchend.passive="touchEnd"
        >
          <iframe
            v-for="layer in layers"
            :key="layer.seq"
            class="book-frame"
            :class="{ 'is-staging': layer.seq !== renderKey }"
            :inert="layer.seq !== renderKey"
            :aria-hidden="layer.seq !== renderKey"
            title="原书排版"
            sandbox="allow-same-origin"
            referrerpolicy="no-referrer"
            :srcdoc="layer.content.original?.document"
            @load="onFrameLoad($event, layer.seq)"
          />
          <div
            v-if="chapter && !chapter.original"
            ref="scroller"
            tabindex="0"
            aria-label="章节正文"
            class="read-scroll"
            :class="{ 'is-paged': settings.paged }"
            @scroll.passive="onScroll"
            @pointerdown="cancelRestore"
          >
            <div class="reader-inner" ref="bodyEl">
              <div ref="flow" class="page-flow" @scroll.passive="onScroll">
                <h1 v-if="titlePlan.supplement" class="reader-chapter-title">{{ titlePlan.supplement }}</h1>
                <div class="reader-body" v-memo="[chapter, titlePlan.lead]">
                  <template v-for="(b, i) in chapter?.blocks" :key="i">
                    <hr v-if="b.t === 'hr'" class="blk blk-hr" :data-a="b.a" />
                    <figure v-else-if="b.t === 'img'" class="blk blk-img" :data-a="b.a">
                      <img
                        :src="assetUrl(b.src)"
                        :alt="b.x || '插图'"
                        loading="lazy"
                        decoding="async"
                        @load="queueLayout"
                        @error="queueLayout"
                        @click="openImage(b.src)"
                      />
                      <figcaption v-if="b.x">{{ b.x }}</figcaption>
                    </figure>
                    <div
                      v-else
                      class="blk"
                      :class="['blk-' + b.t, i === titlePlan.lead && 'blk-lead']"
                      :data-a="b.a"
                    >
                      {{ b.x }}
                    </div>
                  </template>
                </div>
              </div>
            </div>
          </div>
          <span v-if="!chapter && (booting || loadingChapter)" role="status" class="chapter-loading"
            >正在排版…</span
          >
        </div>
        <footer v-if="!fatal && detail" class="read-foot">
          <template v-if="settings.paged">
            <AppButton
              variant="ghost"
              size="sm"
              square
              icon="i-lucide-chevrons-left"
              title="上一章（Shift + ←）"
              :disabled="index <= 0"
              @click="prev"
            />
            <AppButton
              variant="ghost"
              size="sm"
              icon="i-lucide-chevron-left"
              aria-label="上一页"
              title="上一页（←）"
              :disabled="!ready || (index <= 0 && !pageNo)"
              @click="turn(-1)"
            >
              <span class="hidden sm:block">上一页</span>
            </AppButton>
            <div class="flex min-w-0 flex-1 items-center justify-center gap-3">
              <span class="page-counter mono-num whitespace-nowrap" aria-live="polite" aria-atomic="true">
                {{ pageNo + 1 }} / {{ pageCount }} 页
              </span>
              <input
                v-if="pageCount > 1"
                type="range"
                aria-label="跳转本章页码"
                min="1"
                :max="pageCount"
                :value="pageNo + 1"
                class="ui-range min-w-10 max-w-[280px] flex-1"
                :style="{ '--range-pct': (pageNo / (pageCount - 1)) * 100 + '%' }"
                @input="jumpPage(Number(($event.target as HTMLInputElement).value) - 1)"
                @pointerup="($event.target as HTMLInputElement).blur()"
              />
              <span class="mono-num hidden sm:inline" title="全书阅读进度">{{ Math.round(overall * 100) }}%</span>
            </div>
            <AppButton
              variant="ghost"
              size="sm"
              trailing="i-lucide-chevron-right"
              aria-label="下一页"
              title="下一页（→）"
              :disabled="!ready || (index >= detail.chapterCount - 1 && pageNo >= pageCount - 1)"
              @click="turn(1)"
            >
              <span class="hidden sm:block">下一页</span>
            </AppButton>
            <AppButton
              variant="ghost"
              size="sm"
              square
              icon="i-lucide-chevrons-right"
              title="下一章（Shift + →）"
              :disabled="index >= detail.chapterCount - 1"
              @click="next"
            />
          </template>
          <template v-else>
            <AppButton
              variant="ghost"
              size="sm"
              icon="i-lucide-chevron-left"
              :disabled="index <= 0"
              title="上一章（←）"
              @click="prev"
              ><span class="hidden sm:block">上一章</span></AppButton
            >
            <div class="flex min-w-0 flex-1 items-center justify-center gap-3">
              <span class="mono-num whitespace-nowrap">{{ index + 1 }} / {{ detail.chapterCount }}</span>
              <input
                v-if="detail.chapterCount > 1"
                aria-label="跳转章节"
                type="range"
                min="1"
                :max="detail.chapterCount"
                :value="index + 1"
                class="ui-range min-w-10 max-w-[280px] flex-1"
                :style="{ '--range-pct': (index / (detail.chapterCount - 1)) * 100 + '%' }"
                @change="openSection(Number(($event.target as HTMLInputElement).value) - 1)"
              />
              <span class="mono-num">{{ Math.round(overall * 100) }}%</span>
            </div>
            <AppButton
              variant="ghost"
              size="sm"
              trailing="i-lucide-chevron-right"
              :disabled="index >= detail.chapterCount - 1"
              title="下一章（→）"
              @click="next"
              ><span class="hidden sm:block">下一章</span></AppButton
            >
          </template>
        </footer>
        <AppButton
          v-if="footnoteReturn"
          size="sm"
          class="absolute bottom-16 left-4 z-10 shadow-sm"
          icon="i-lucide-undo-2"
          @click="returnFromNote"
          >返回原处</AppButton
        >
        <button
          v-if="settingsOpen"
          class="absolute inset-0 z-20 cursor-default"
          aria-label="收起阅读设置"
          @click="settingsOpen = false"
        />

        <!-- 设置抽屉 -->
        <transition
          enter-active-class="transition duration-200 ease-out"
          enter-from-class="translate-x-6 opacity-0"
          leave-active-class="transition duration-150 ease-in"
          leave-to-class="translate-x-6 opacity-0"
        >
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
              <Segmented
                class="mb-3"
                :model-value="original ? 'original' : 'plain'"
                :options="[
                  { label: '简洁排版', value: 'plain' },
                  { label: '原书排版', value: 'original' },
                ]"
                @update:model-value="setMode"
              />
              <TypographyPanel :original="original" />
              <p
                class="mt-3 border-t pt-2.5 text-[11px] leading-relaxed"
                :style="{ borderColor: 'var(--c-line)', color: 'var(--c-faint)' }"
              >
                {{ original ? '备用字体' : '当前字体' }}　{{ fontOf(settings.fontFamily).name }} ·
                设置仅保存在本浏览器，不同设备各自独立。
              </p>
            </div>
          </div>
        </transition>
      </div>
    </div>

    <ImageViewer v-if="lightbox" :src="lightbox" @close="closeImage" />
  </div>
</template>
