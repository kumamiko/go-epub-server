import { reactive } from 'vue'
import type { ReaderSettings } from './api'

// 默认排版参数（偏中文阅读习惯）
export const DEFAULTS: ReaderSettings = {
  fontFamily: 'songti',
  fontSize: 19,
  fontWeight: 400,
  lineHeight: 1.9,
  paragraphSpacing: 0.8,
  textIndent: 2,
  letterSpacing: 0.02,
  textAlign: 'justify',
  pageMargin: 56,
  pageMarginTop: 48,
  maxWidth: 760,
  theme: 'paper',
  bgColor: '',
  textColor: '',
  paged: true,
  showRuler: true,
  chapterTitle: true,
}

const LS_KEY = 'go-epub:settings'

// 隐私模式/禁用存储时降级为纯内存，不影响阅读
export const storageAvailable = (() => {
  try {
    const probe = '__go_epub_probe__'
    localStorage.setItem(probe, '1')
    localStorage.removeItem(probe)
    return true
  } catch {
    return false
  }
})()

const THEME_KEYS = ['paper', 'sepia', 'green', 'gray', 'night', 'black', 'custom']

function num(v: unknown, lo: number, hi: number, fallback: number): number {
  const n = typeof v === 'string' ? Number(v) : typeof v === 'number' ? v : Number.NaN
  if (!Number.isFinite(n)) return fallback
  return Math.min(hi, Math.max(lo, n))
}

function bool(v: unknown, fallback: boolean): boolean {
  return typeof v === 'boolean' ? v : fallback
}

function color(v: unknown): string {
  return typeof v === 'string' && /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/.test(v.trim()) ? v.trim() : ''
}

// sanitize 把任意来源（历史版本、手改、导入文件）收敛成合法设置
export function sanitize(input: unknown): ReaderSettings {
  const src = (input && typeof input === 'object' ? input : {}) as Record<string, unknown>
  const font = typeof src.fontFamily === 'string' ? src.fontFamily.trim().slice(0, 200) : ''
  const theme = String(src.theme)
  return {
    fontFamily: font || DEFAULTS.fontFamily,
    fontSize: num(src.fontSize, 12, 40, DEFAULTS.fontSize),
    fontWeight: src.fontWeight === 500 ? 500 : 400,
    lineHeight: num(src.lineHeight, 1.2, 3, DEFAULTS.lineHeight),
    paragraphSpacing: num(src.paragraphSpacing, 0, 2.5, DEFAULTS.paragraphSpacing),
    textIndent: num(src.textIndent, 0, 4, DEFAULTS.textIndent),
    letterSpacing: num(src.letterSpacing, -0.05, 0.3, DEFAULTS.letterSpacing),
    textAlign: src.textAlign === 'left' ? 'left' : 'justify',
    pageMargin: num(src.pageMargin, 0, 180, DEFAULTS.pageMargin),
    pageMarginTop: num(src.pageMarginTop, 0, 180, DEFAULTS.pageMarginTop),
    maxWidth: num(src.maxWidth, 420, 1400, DEFAULTS.maxWidth),
    theme: THEME_KEYS.includes(theme) ? theme : DEFAULTS.theme,
    bgColor: color(src.bgColor),
    textColor: color(src.textColor),
    paged: bool(src.paged, DEFAULTS.paged),
    showRuler: bool(src.showRuler, DEFAULTS.showRuler),
    chapterTitle: bool(src.chapterTitle, DEFAULTS.chapterTitle),
  }
}

function readLocal(): ReaderSettings {
  if (!storageAvailable) return { ...DEFAULTS }
  try {
    const raw = localStorage.getItem(LS_KEY)
    if (!raw) return { ...DEFAULTS }
    return sanitize(JSON.parse(raw))
  } catch {
    return { ...DEFAULTS }
  }
}

// 设置只存本机：手机与桌面各自独立，互不覆盖；换设备时可用导出/导入迁移
export const settings = reactive<ReaderSettings>(readLocal())

function persist() {
  if (!storageAvailable) return
  try {
    localStorage.setItem(LS_KEY, JSON.stringify(settings))
  } catch {
    /* 配额满或隐私模式：保持内存态即可 */
  }
}

export function patchSettings(p: Partial<ReaderSettings>) {
  Object.assign(settings, p)
  // 同步落盘：单次仅数百字节，不做防抖，避免关页丢设置
  persist()
}

export function resetSettings() {
  patchSettings({ ...DEFAULTS })
}

export function exportSettingsJSON(): string {
  return JSON.stringify(settings, null, 2)
}

// importSettingsJSON 解析并收敛外部 JSON
export function importSettingsJSON(text: string): { ok: boolean; error?: string } {
  try {
    const raw = JSON.parse(text)
    if (!raw || typeof raw !== 'object' || Array.isArray(raw) || !Object.keys(DEFAULTS).some((key) => key in raw))
      return { ok: false, error: '文件内容不是有效的设置对象' }
    patchSettings(sanitize(raw))
    return { ok: true }
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'JSON 解析失败' }
  }
}
