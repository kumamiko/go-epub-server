import type { Block, TocItem } from './api'

// 只用规范化文本做比较，原有字形、段落及锚点不变。
const norm = (s: string) =>
  s
    .normalize('NFKC')
    .replace(/[\s\u200b\ufeff]+/gu, '')
    .toLowerCase()
const semantic = (b: Block) => /^h[1-6]$/.test(b.t)
const ordinal =
  /^(?:第[〇零一二三四五六七八九十百千万两0-9]+[部卷篇章节回幕话集]|卷[〇零一二三四五六七八九十百千万两0-9]+|(?:chapter|part|book)\s+(?:[0-9]+|[ivxlcdm]+)\b|序章|楔子|后记|尾声|番外)/iu
const withoutNumber = (s: string) =>
  norm(
    s
      .normalize('NFKC')
      .trim()
      .replace(ordinal, '')
      .replace(/^[\s:、.·—-]+/u, ''),
  )

// 不使用子串匹配。只有整行相同、去掉章号后相同，或明确的章号行才作为标题。
function matches(text: string, name: string) {
  if (norm(text) === norm(name)) return true
  const a = withoutNumber(text)
  const b = withoutNumber(name)
  return a.length > 0 && a === b && (ordinal.test(text.trim()) || ordinal.test(name.trim()))
}

export function planTitle(
  blocks: readonly Block[],
  name: string,
  book: string,
  auto: boolean,
  entries: readonly Pick<TocItem, 'anchor' | 'title'>[] = [],
) {
  const candidate = name.trim()
  const key = norm(candidate)
  const first = blocks.findIndex((b) => b.t !== 'img' && b.t !== 'hr' && b.x.trim())
  const front = blocks[first]
  const text = front?.x.trim() ?? ''
  const inPlace =
    !!front &&
    (semantic(front) ||
      (text.length <= 96 &&
        front.t === 'p' &&
        (matches(text, candidate) || (ordinal.test(text) && !/[。？！!?；;]/u.test(text)))))
  const result = {
    heading: inPlace ? text : '',
    lead: inPlace && (auto || semantic(front)) ? first : -1,
    supplement: '',
  }
  if (!auto || first !== 0 || inPlace || !key || key === norm(book) || candidate.length > 120) return result
  // 书内图片、题记后的标题、拆成两段的标题都留在原处。
  if (blocks.slice(0, 3).some(semantic)) return result
  const next = blocks[1]
  if (text.length <= 96 && next?.t === 'p' && next.x.length <= 96 && norm(text + next.x) === key) return result
  // 某些 EPUB 把多个小节合成一个文件，首个目录项不一定指向页首。
  const named = entries.filter((e) => norm(e.title) === key)
  if (named.length && named.every((e) => e.anchor && e.anchor !== front.a && !front.aliases?.includes(e.anchor)))
    return result
  if (blocks.some((b) => (semantic(b) || b.t === 'p') && b.x.length <= 160 && norm(b.x) === key)) return result
  return { ...result, supplement: candidate }
}
