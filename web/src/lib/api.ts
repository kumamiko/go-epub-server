// 与 Go 后端通信的极薄封装

export interface ChapterRef {
  href: string
  title: string
}

export interface TocItem {
  title: string
  chapter: number
  anchor?: string
  children?: TocItem[]
}

export interface Book {
  id: number
  path: string
  title: string
  author: string
  publisher: string
  language: string
  description: string
  version: string
  size: number
  mtime: number
  chapterCount: number
  addedAt: number
  openedAt: number
  chapter: number
  offset: number
  percent: number
  progressTitle: string
  finished: boolean
  available: boolean
  hasCover: boolean
  coverPending?: boolean
  revision?: string
}

export interface BookDetail extends Book {
  chapters: ChapterRef[]
  toc: TocItem[]
}

export interface Block {
  t: string
  x: string
  a?: string
  aliases?: string[]
  /** 仅 t=img 时存在：图片在 EPUB 内的路径 */
  src?: string
}

export interface ChapterContent {
  bookId: number
  index: number
  title: string
  chapterCount: number
  prev: number
  next: number
  blocks: Block[]
  generated?: boolean
  original?: { title: string; document: string }
}

export interface Bookmark {
  id: number
  bookId: number
  chapter: number
  offset: number
  percent: number
  title: string
  snippet: string
  createdAt: number
}

export interface FsEntry {
  name: string
  path: string
  isDir: boolean
  size: number
  isEpub: boolean
  mtime: number
}

export interface FsListing {
  path: string
  parent: string
  entries: FsEntry[]
  roots: FsEntry[]
  isWindows: boolean
  home: string
}

export interface ReaderSettings {
  fontFamily: string
  fontSize: number
  fontWeight: number
  lineHeight: number
  paragraphSpacing: number
  textIndent: number
  letterSpacing: number
  textAlign: string
  pageMargin: number
  pageMarginTop: number
  maxWidth: number
  theme: string
  bgColor: string
  textColor: string
  paged: boolean
  showRuler: boolean
  chapterTitle: boolean
}

async function request<T>(url: string, init?: RequestInit & { json?: unknown }): Promise<T> {
  const opts: RequestInit = { ...init }
  if (init?.json !== undefined) {
    opts.method = init.method ?? 'POST'
    opts.headers = { 'Content-Type': 'application/json', ...(init.headers || {}) }
    opts.body = JSON.stringify(init.json)
  }
  const res = await fetch(url, opts)
  if (res.ok) return (await res.json()) as T
  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = text
    }
  }
  const msg = (data as { error?: string })?.error
  throw new Error(msg || `请求失败 (${res.status})`)
}

export const api = {
  meta: () => request<Record<string, unknown>>('/api/meta'),
  stats: () => request<{ stats: Record<string, number>; memory: Record<string, unknown> }>('/api/stats'),

  listBooks: () => request<{ books: Book[] }>('/api/books'),
  getBook: (id: number) => request<BookDetail>(`/api/books/${id}`),
  addBook: (path: string) => request<{ book: Book; existed: boolean }>('/api/books', { json: { path } }),
  scanDir: (dir: string, recursive: boolean) =>
    request<{ added: number; existed: number; failed: string[]; found: number; truncated: boolean }>(
      '/api/books/scan',
      {
        json: { dir, recursive },
      },
    ),
  deleteBook: (id: number) => request<{ ok: boolean }>(`/api/books/${id}`, { method: 'DELETE' }),
  batchDelete: (ids: number[]) => request<{ deleted: number }>('/api/books/batch-delete', { json: { ids } }),
  refreshBook: (id: number) => request<{ book: Book }>(`/api/books/${id}/refresh`, { method: 'POST' }),
  refreshAll: () =>
    request<{ updated: number; missing: string[]; failed: string[] }>('/api/books/refresh', { method: 'POST' }),

  chapter: (id: number, index: number, original = false, signal?: AbortSignal) =>
    request<ChapterContent>(`/api/books/${id}/chapter?index=${index}${original ? '&layout=original' : ''}`, {
      signal,
    }),

  saveProgress: (
    id: number,
    body: { chapter: number; offset: number; percent: number; title: string; finished: boolean },
  ) => request<{ ok: boolean }>(`/api/books/${id}/progress`, { method: 'PUT', json: body, keepalive: true }),

  listBookmarks: (id: number) => request<{ bookmarks: Bookmark[] }>(`/api/books/${id}/bookmarks`),
  addBookmark: (id: number, body: Omit<Bookmark, 'id' | 'bookId' | 'createdAt'>) =>
    request<Bookmark>(`/api/books/${id}/bookmarks`, { json: body }),
  deleteBookmark: (id: number) => request<{ ok: boolean }>(`/api/bookmarks/${id}`, { method: 'DELETE' }),

  listFS: (path: string) => request<FsListing>(`/api/fs?path=${encodeURIComponent(path)}`),
}

export function formatSize(bytes: number): string {
  if (!bytes) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

export function formatDate(unix: number): string {
  if (!unix) return '—'
  const d = new Date(unix * 1000)
  const now = Date.now()
  const diff = now - d.getTime()
  if (diff < 60_000) return '刚刚'
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)} 分钟前`
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)} 小时前`
  if (diff < 7 * 86_400_000) return `${Math.floor(diff / 86_400_000)} 天前`
  return d.toLocaleDateString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' })
}

export function coverUrl(b: Book) {
  return b.hasCover || b.coverPending ? `/api/books/${b.id}/cover?v=${b.revision || b.mtime}&w=400` : ''
}
