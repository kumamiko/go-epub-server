const generic =
  /^(?:serif|sans-serif|monospace|system-ui|ui-(?:serif|sans-serif|monospace|rounded)|emoji|math|cursive|fantasy|fangsong)$/i
const fallback = 'var(--epub-user-font)'

// CSSOM 已展开绝大多数 font 简写。保留带逗号的引号字体、转义字符与 var()。
export function fontStack(value: string) {
  if (!value || /^(inherit|unset)$/i.test(value) || value.includes('var(--epub-user-font')) return value
  if (/^(initial|revert|revert-layer)$/i.test(value)) return fallback
  const items: string[] = []
  let quote = '',
    start = 0,
    depth = 0
  for (let i = 0; i < value.length; i++) {
    const c = value[i]
    if (c === '\\') {
      i++
      continue
    }
    if (quote) {
      if (c === quote) quote = ''
      continue
    }
    if (c === '"' || c === "'") quote = c
    else if (c === '(') depth++
    else if (c === ')') depth--
    else if (c === ',' && !depth) {
      items.push(value.slice(start, i).trim())
      start = i + 1
    }
  }
  items.push(value.slice(start).trim())
  const at = items.findIndex((name) => generic.test(name))
  items.splice(at < 0 ? items.length : at, 0, fallback)
  return items.join(', ')
}
