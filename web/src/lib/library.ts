import { computed, reactive, ref, shallowRef } from 'vue'
import { api, type Book } from './api'

export const books = shallowRef<Book[]>([])
export const loading = ref(false)
export const error = ref('')
export const query = ref('')
export const filter = ref<'all' | 'reading' | 'finished' | 'unread'>('all')
export const stats = ref({ total: 0, reading: 0, finished: 0, bookmarks: 0 })
export const mem = ref<{ heapAllocMB?: number; goroutines?: number }>({})

// ---------------------------------------------------------------- 排序

export type SortKey = 'recent' | 'added' | 'title' | 'author'

export const SORTS: { value: SortKey; label: string }[] = [
  { value: 'recent', label: '最近阅读' },
  { value: 'added', label: '加入时间' },
  { value: 'title', label: '书名' },
  { value: 'author', label: '作者' },
]

export const sortKey = ref<SortKey>('recent')

const collator = new Intl.Collator('zh-Hans-CN', { numeric: true, sensitivity: 'base' })

let loadVersion = 0
export async function loadBooks() {
  const version = ++loadVersion
  loading.value = true
  error.value = ''
  try {
    const [{ books: list }, s] = await Promise.all([api.listBooks(), api.stats()])
    if (version !== loadVersion) return
    books.value = list
    stats.value = s.stats as typeof stats.value
    mem.value = s.memory
  } catch (e) {
    if (version !== loadVersion) return
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

export const filteredBooks = computed(() => {
  const q = query.value.trim().toLowerCase()
  return books.value.filter((b) => {
    if (filter.value === 'reading' && (b.finished || !b.openedAt)) return false
    if (filter.value === 'unread' && (b.finished || b.openedAt)) return false
    if (filter.value === 'finished' && !b.finished) return false
    if (!q) return true
    return (
      b.title.toLowerCase().includes(q) || b.author.toLowerCase().includes(q) || b.path.toLowerCase().includes(q)
    )
  })
})

export const sortedBooks = computed(() => {
  const list = [...filteredBooks.value]
  switch (sortKey.value) {
    case 'added':
      list.sort((a, b) => b.addedAt - a.addedAt)
      break
    case 'title':
      list.sort((a, b) => collator.compare(a.title, b.title))
      break
    case 'author':
      list.sort(
        (a, b) =>
          collator.compare(a.author || '未知作者', b.author || '未知作者') || collator.compare(a.title, b.title),
      )
      break
    default:
      // recent：沿用后端顺序（opened_at / added_at 倒序）
      break
  }
  return list
})

// ---------------------------------------------------------------- 分页

export const PAGE_SIZES = [50, 100, 200]
export const DEFAULT_PAGE_SIZE = 50

function readPageSize(): number {
  try {
    const v = Number(localStorage.getItem('go-epub:page-size'))
    return PAGE_SIZES.includes(v) ? v : DEFAULT_PAGE_SIZE
  } catch {
    return DEFAULT_PAGE_SIZE
  }
}

export const pageSize = ref(readPageSize())
export const page = ref(1)

export const totalCount = computed(() => sortedBooks.value.length)
export const totalPages = computed(() => Math.max(1, Math.ceil(totalCount.value / pageSize.value)))

export const pagedBooks = computed(() => {
  const start = (page.value - 1) * pageSize.value
  return sortedBooks.value.slice(start, start + pageSize.value)
})

export const rangeStart = computed(() => (totalCount.value === 0 ? 0 : (page.value - 1) * pageSize.value + 1))
export const rangeEnd = computed(() => Math.min(page.value * pageSize.value, totalCount.value))

// 页码：首尾页常驻，中间用省略号
export const pageItems = computed<(number | '...')[]>(() => {
  const total = totalPages.value
  const cur = page.value
  if (total <= 7) return Array.from({ length: total }, (_, i) => i + 1)

  const items: (number | '...')[] = [1]
  const start = Math.max(2, cur - 1)
  const end = Math.min(total - 1, cur + 1)
  if (start > 2) items.push('...')
  for (let i = start; i <= end; i++) items.push(i)
  if (end < total - 1) items.push('...')
  items.push(total)
  return items
})

export function goPage(n: number) {
  page.value = Math.min(totalPages.value, Math.max(1, n))
}

export function setPageSize(n: number) {
  pageSize.value = n
  try {
    localStorage.setItem('go-epub:page-size', String(n))
  } catch {
    /* 隐私模式忽略 */
  }
  page.value = 1
}

// 书被删/筛选变化后，页码可能越界
export function clampPage() {
  if (page.value > totalPages.value) page.value = totalPages.value
  if (page.value < 1) page.value = 1
}

// ---------------------------------------------------------------- 多选

export const selecting = ref(false)
export const selected = reactive(new Set<number>())

export function toggleSelecting() {
  selecting.value = !selecting.value
  if (!selecting.value) selected.clear()
}

export function toggleSelect(id: number) {
  if (selected.has(id)) selected.delete(id)
  else selected.add(id)
}

// 全选当前页（跨页选择会保留）
export function selectAllOnPage() {
  for (const b of pagedBooks.value) selected.add(b.id)
}

export function clearSelection() {
  selected.clear()
}

export async function deleteSelected(): Promise<number> {
  const ids = [...selected]
  if (!ids.length) return 0
  const snapshot = new Set(ids)
  const res = await api.batchDelete(ids)
  books.value = books.value.filter((b) => !snapshot.has(b.id))
  selected.clear()
  selecting.value = false
  clampPage()
  const s = await api.stats()
  stats.value = s.stats as typeof stats.value
  return res.deleted
}

// 最近在读的一本（用于「继续阅读」）
export const continueBook = computed<Book | null>(() => {
  return books.value.find((b) => b.openedAt > 0 && !b.finished && b.available) ?? null
})

export async function removeBook(id: number) {
  await api.deleteBook(id)
  books.value = books.value.filter((b) => b.id !== id)
  selected.delete(id)
  clampPage()
  const s = await api.stats()
  stats.value = s.stats as typeof stats.value
}

export function percentText(b: Book): string {
  if (b.finished) return '已读完'
  if (!b.openedAt && b.percent <= 0) return '未读'
  return `${Math.round(b.percent * 100)}%`
}
