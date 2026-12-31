// 一章的页面由浏览器的多列排版生成，保留原始 DOM、注音、链接和文本选择。
export function clamp(value: number, min: number, max: number) {
  return Math.min(max, Math.max(min, value))
}

export function pageAt(fraction: number, count: number) {
  return Math.round(clamp(fraction, 0, 1) * Math.max(0, count - 1))
}
export function pageFraction(page: number, count: number) {
  return count <= 1 ? 1 : clamp(page / (count - 1), 0, 1)
}

export function measureColumns(el: HTMLElement) {
  const css = el.ownerDocument.defaultView!.getComputedStyle(el)
  const vertical = /^(vertical|sideways)/.test(css.writingMode)
  const rtl = css.direction === 'rtl'
  const bounds = el.getBoundingClientRect()
  // 使用带小数的实际栏宽，防止非整数缩放时翻到后面逐页偏移。
  const stride = Math.max(1, vertical ? bounds.height : bounds.width)
  const extent = vertical ? el.scrollHeight : el.scrollWidth
  const count = Math.max(1, Math.round(extent / stride))
  function read() {
    return clamp(Math.round(Math.abs(vertical ? el.scrollTop : el.scrollLeft) / stride), 0, count - 1)
  }
  function write(n: number) {
    const page = clamp(Math.round(n), 0, count - 1)
    const offset = (rtl ? -1 : 1) * page * stride
    if (vertical) el.scrollTop = offset
    else el.scrollLeft = offset
    return page
  }
  function locate(target: Element | Range) {
    const rect = target.getClientRects()[0] || target.getBoundingClientRect()
    const start = el.getBoundingClientRect()
    const delta = vertical
      ? rtl
        ? start.bottom - rect.bottom
        : rect.top - start.top
      : rtl
        ? start.right - rect.right
        : rect.left - start.left
    const current = Math.abs(vertical ? el.scrollTop : el.scrollLeft)
    return clamp(Math.floor((current + delta + 1) / stride), 0, count - 1)
  }
  return { count, read, write, locate }
}

// 阅读区顶部的实际文本节点与字内偏移，用于同一章节重新排版后的定位。
export function readingPoint(el: HTMLElement): Range | null {
  const doc = el.ownerDocument
  const box =
    el === doc.scrollingElement
      ? { left: 0, top: 0, width: el.clientWidth, height: el.clientHeight }
      : el.getBoundingClientRect()
  for (let h = 10; h < Math.min(180, box.height); h += 24) {
    const x = box.left + box.width * 0.32
    const y = box.top + h
    let range: Range | null = null
    if (doc.caretPositionFromPoint) {
      const cp = doc.caretPositionFromPoint(x, y)
      if (cp) {
        range = doc.createRange()
        range.setStart(cp.offsetNode, cp.offset)
        range.collapse(true)
      }
    } else if (doc.caretRangeFromPoint) range = doc.caretRangeFromPoint(x, y)
    if (!range || range.startContainer.nodeType !== 3 || !el.contains(range.startContainer)) continue
    const r = range.getBoundingClientRect()
    if (
      r.height &&
      r.left >= box.left - 1 &&
      r.left < box.left + box.width &&
      r.top >= box.top - 2 &&
      r.top < box.top + box.height
    )
      return range
  }
  return null
}

// 隔开一次触控板滑动产生的连串事件，独立的鼠标滚轮刻度仍能快速翻页。
export function wheelGesture() {
  let last = -Infinity,
    moved = 0,
    dir = 0,
    consumed = false
  return (distance: number, now: number) => {
    const sign = Math.sign(distance)
    if (!sign) return 0
    if (now - last > 145 || dir !== sign) {
      consumed = false
      moved = 0
    }
    const notch = Math.abs(distance) >= 95 && now - last > 60
    last = now
    dir = sign
    if (consumed && !notch) return 0
    moved += Math.abs(distance)
    if (moved < 34) return 0
    consumed = true
    moved = 0
    return sign
  }
}
