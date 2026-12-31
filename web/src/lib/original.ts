import type { ReaderSettings } from './api'
import { readerVars, themeOf } from './theme'
import { fontStack } from './fontStack'

function addFallback(style: CSSStyleDeclaration) {
  const current = style.getPropertyValue('font-family')
  if (!current) return
  const value = fontStack(current)
  if (current !== value) style.setProperty('font-family', value, style.getPropertyPriority('font-family'))
}

// 不改动 @font-face 的家族名。字体是否安装、字形是否缺失由浏览器逐字判定。
export function prepareFonts(doc: Document) {
  function visit(rules: CSSRuleList) {
    for (const rule of rules) {
      if (rule.type === 1) addFallback((rule as CSSStyleRule).style)
      // 慢字体超过切章的等待时间时，让备用字体先显示。
      if (rule.type === 5) (rule as CSSFontFaceRule).style.setProperty('font-display', 'swap')
      if ('cssRules' in rule) visit((rule as CSSGroupingRule).cssRules)
    }
  }
  for (const sheet of doc.styleSheets) visit(sheet.cssRules)
  for (const el of doc.querySelectorAll<HTMLElement>('[style],font[face]')) {
    if (el.tagName === 'FONT' && !el.style.fontFamily) el.style.fontFamily = el.getAttribute('face') || ''
    addFallback(el.style)
  }
}

export function styleBook(doc: Document, settings: ReaderSettings) {
  const vars = readerVars(settings)
  const root = doc.documentElement
  root.style.setProperty('--epub-user-font', vars['--r-font'])
  root.style.setProperty('--paper-bg', vars['--r-bg'])
  root.style.setProperty('--paper-ink', vars['--r-fg'])
  root.style.setProperty('--book-size', vars['--r-size'])
  root.toggleAttribute('data-paged', settings.paged)
  const x = Math.min(settings.pageMargin, Math.round((doc.defaultView?.innerWidth || 0) * 0.07))
  const y = settings.paged
    ? Math.min(settings.pageMarginTop, Math.round((doc.defaultView?.innerHeight || 0) * 0.08))
    : settings.pageMarginTop
  root.style.setProperty('padding', `${y}px ${x}px`, 'important')
  root.style.setProperty('--epub-page-height', `calc(100vh - ${2 * y}px)`)
  root.toggleAttribute('data-night', !!themeOf(settings.theme).dark)
}

export function onBookClick(
  event: MouseEvent,
  jump: (idx: number, anchor: string) => void,
  enlarge: (url: string) => void,
) {
  const target = event.target as Element | null
  const link = target?.closest('a')
  if (link) {
    event.preventDefault()
    if (link.hasAttribute('data-chapter'))
      jump(Number(link.getAttribute('data-chapter')), link.getAttribute('data-anchor') || '')
    return
  }
  const img = target?.closest('img,image')
  const url = img?.getAttribute('src') || img?.getAttribute('href')
  if (url?.startsWith('/api/books/')) enlarge(url)
}
