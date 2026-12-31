import type { ReaderSettings } from './api'

export interface ReadingTheme {
  key: string
  name: string
  bg: string
  fg: string
  soft: string
  line: string
  dark?: boolean
}

// 阅读主题：覆盖常见纸质/屏幕阅读场景
export const THEMES: ReadingTheme[] = [
  { key: 'paper', name: '纸白', bg: '#fbfaf6', fg: '#2a2620', soft: '#8a7f6d', line: 'rgba(42,38,32,.12)' },
  { key: 'sepia', name: '羊皮', bg: '#f0e2c8', fg: '#4a3826', soft: '#8d7351', line: 'rgba(74,56,38,.14)' },
  { key: 'green', name: '护眼', bg: '#dfe9d8', fg: '#2e3a2b', soft: '#6c7a64', line: 'rgba(46,58,43,.14)' },
  { key: 'gray', name: '素灰', bg: '#e8e7e3', fg: '#2c2b28', soft: '#77746c', line: 'rgba(44,43,40,.12)' },
  { key: 'night', name: '夜间', bg: '#1c1d1f', fg: '#b8b5ad', soft: '#767369', line: 'rgba(184,181,173,.14)', dark: true },
  { key: 'black', name: '纯黑', bg: '#000000', fg: '#a9a9a9', soft: '#5e5e5e', line: 'rgba(169,169,169,.16)', dark: true },
]

export function themeOf(key: string): ReadingTheme {
  return THEMES.find((t) => t.key === key) ?? THEMES[0]
}

export interface FontOption {
  key: string
  name: string
  stack: string
  note: string
}

// 全部使用系统字体，离线可用
export const FONTS: FontOption[] = [
  {
    key: 'songti',
    name: '宋体',
    stack: '"Songti SC", "SimSun", "Noto Serif CJK SC", "Source Han Serif SC", serif',
    note: '经典书页，长文首选',
  },
  {
    key: 'heiti',
    name: '黑体',
    stack: '"PingFang SC", "Microsoft YaHei", "Noto Sans CJK SC", "Source Han Sans SC", sans-serif',
    note: '清晰现代，屏幕友好',
  },
  {
    key: 'kaiti',
    name: '楷体',
    stack: '"Kaiti SC", "KaiTi", "STKaiti", "Kaiti TC", serif',
    note: '手写质感，适合散文',
  },
  {
    key: 'fangsong',
    name: '仿宋',
    stack: '"FangSong", "STFangsong", "FangSong_GB2312", serif',
    note: '公文气质，端正清秀',
  },
  {
    key: 'serif',
    name: '西文衬线',
    stack: 'Georgia, "Times New Roman", "Iowan Old Style", serif',
    note: '英文书页质感',
  },
  {
    key: 'sans',
    name: '无衬线',
    stack: '-apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif',
    note: '简洁中性',
  },
  {
    key: 'mono',
    name: '等宽',
    stack: '"SF Mono", Consolas, "Courier New", monospace',
    note: '代码与技术文档',
  },
]

// 常用中文字体的探测候选：仅用 canvas 测宽度，判断本机是否安装
export const FONT_CANDIDATES = [
  '微软雅黑',
  'Microsoft YaHei',
  '思源黑体',
  'Source Han Sans SC',
  'Noto Sans CJK SC',
  '思源宋体',
  'Source Han Serif SC',
  'Noto Serif CJK SC',
  '霞鹜文楷',
  'LXGW WenKai',
  '苹方',
  'PingFang SC',
  '冬青黑体',
  'Hiragino Sans GB',
  '等线',
  'DengXian',
  '黑体',
  'SimHei',
  '宋体',
  'SimSun',
  '楷体',
  'KaiTi',
  '华文楷体',
  'STKaiti',
  '仿宋',
  'FangSong',
  '华文中宋',
  'STZhongsong',
  '方正书宋',
  'FZShuSong-Z01',
  '汉仪旗黑',
  '文泉驿微米黑',
  'WenQuanYi Micro Hei',
  'Georgia',
  'Times New Roman',
  'Cambria',
  'Calibri',
  'Arial',
  'Verdana',
  'DejaVu Serif',
  'DejaVu Sans',
  'Liberation Serif',
  'Noto Serif',
  'Noto Sans',
  'Segoe UI',
  'Helvetica Neue',
  'JetBrains Mono',
  'Fira Code',
  'Consolas',
  'Menlo',
]

// buildStack 把用户输入转成可用的 font-family 值：
// 单个字体名加引号并补中文兜底；已带逗号/引号的整串则原样使用
export function buildStack(input: string): string {
  const v = input.trim()
  if (!v) return FONTS[0].stack
  if (v.includes(',') || v.includes('"') || v.includes("'")) return v
  return `"${v}", "Songti SC", "Noto Serif CJK SC", "Source Han Serif SC", serif`
}

export function isPresetFont(key: string): boolean {
  return FONTS.some((f) => f.key === key)
}

// fontOf 支持预设键名，也支持任意系统字体名
export function fontOf(key: string): FontOption {
  const preset = FONTS.find((f) => f.key === key)
  if (preset) return preset
  if (!key) return FONTS[0]
  return { key, name: key, stack: buildStack(key), note: '自定义字体' }
}

// isFontAvailable 用 canvas 实测宽度判断字体是否存在于当前设备
let detectCanvas: CanvasRenderingContext2D | null = null
const knownFonts = new Map<string, boolean>()
export function isFontAvailable(name: string): boolean {
  if (knownFonts.has(name)) return knownFonts.get(name)!
  try {
    const ctx = detectCanvas ??= document.createElement('canvas').getContext('2d')
    if (!ctx) return false
    const sample = 'mmmmmmmmmmlliWW@中文测试字体'
    const bases = ['monospace', 'serif', 'sans-serif']
    const widthOf = (family: string) => {
      ctx.font = `72px ${family}`
      return ctx.measureText(sample).width
    }
    const baseWidths = bases.map(widthOf)
    const found = bases.some((b, i) => widthOf(`"${name}", ${b}`) !== baseWidths[i])
    knownFonts.set(name, found)
    return found
  } catch {
    return false
  }
}

// readerVars 把设置转成 CSS 变量，驱动 .reader-body 的排版
export function readerVars(s: ReaderSettings): Record<string, string> {
  const t = themeOf(s.theme)
  const bg = s.bgColor || t.bg
  const fg = s.textColor || t.fg
  return {
    '--r-bg': bg,
    '--r-fg': fg,
    '--r-font': fontOf(s.fontFamily).stack,
    '--r-weight': String(s.fontWeight),
    '--r-size': `${s.fontSize}px`,
    '--r-lh': String(s.lineHeight),
    '--r-ps': `${s.paragraphSpacing}em`,
    '--r-indent': `${s.textIndent}em`,
    '--r-ls': `${s.letterSpacing}em`,
    '--r-margin': `${s.pageMargin}px`,
    '--r-mt': `${s.pageMarginTop}px`,
    '--r-width': `${s.maxWidth}px`,
    '--r-align': s.textAlign === 'left' ? 'left' : 'justify',
    '--r-soft': t.soft,
    '--r-line': t.line,
  }
}

// 书封配色：根据书名散列稳定取色，纯 CSS，无图片
const COVER_SET: [string, string][] = [
  ['#334b46', '#1b2c29'],
  ['#6d4126', '#3a2113'],
  ['#3a3a55', '#1e1e2c'],
  ['#7b3344', '#421a23'],
  ['#445b35', '#23301b'],
  ['#5a4430', '#2f2318'],
  ['#2e455e', '#182534'],
  ['#6a3f4d', '#38202a'],
]

export function coverColors(seed: string): [string, string] {
  let h = 0
  for (let i = 0; i < seed.length; i++) h = (h * 31 + seed.charCodeAt(i)) >>> 0
  return COVER_SET[h % COVER_SET.length]
}

export function coverStyle(seed: string) {
  const [a, b] = coverColors(seed)
  return {
    background: `linear-gradient(155deg, ${a} 0%, ${b} 100%)`,
  }
}
