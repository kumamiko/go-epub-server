import assert from 'node:assert/strict'
import test from 'node:test'
import { measureColumns, pageAt, pageFraction, wheelGesture } from '../src/lib/pages.ts'

test('书签与章内相对进度往返，兼容旧版滚动进度', () => {
  assert.equal(pageAt(-1, 5), 0)
  assert.equal(pageAt(0.53, 5), 2)
  assert.equal(pageAt(1.01, 5), 4)
  assert.equal(pageFraction(0, 1), 1)
  for (const count of [1, 2, 3, 8, 97, 2001]) {
    for (let i = 0; i < count; i++) assert.equal(pageAt(pageFraction(i, count), count), i)
  }
})

test('触控板惯性只翻一次，换方向与独立的滚轮刻度正常翻页', () => {
  const step = wheelGesture()
  assert.equal(step(0, 0), 0)
  assert.equal(step(12, 10), 0)
  assert.equal(step(27, 30), 1)
  assert.equal(step(40, 45), 0)
  assert.equal(step(56, 65), 0)
  assert.equal(step(100, 255), 1)
  assert.equal(step(100, 360), 1)
  assert.equal(step(-120, 365), -1)
})

function surface(writingMode = 'horizontal-tb', direction = 'ltr') {
  return {
    ownerDocument: { defaultView: { getComputedStyle: () => ({ writingMode, direction }) } },
    getBoundingClientRect: () => ({ left: 12, right: 352.5, top: 20, bottom: 580, width: 340.5, height: 560 }),
    scrollWidth: 34050,
    scrollHeight: 2800,
    scrollTop: 0,
    scrollLeft: 0,
  }
}

test('横排按精确栏宽定位，不在长章节末尾累积整像素误差', () => {
  const el = surface()
  const pages = measureColumns(el)
  assert.equal(pages.count, 100)
  assert.equal(pages.write(108), 99)
  assert.equal(el.scrollLeft, 33709.5)
  assert.equal(pages.read(), 99)
  assert.equal(pages.locate({ getClientRects: () => [{ left: 12 - 4 * 340.5 }] }), 95)
  assert.equal(pages.write(-1), 0)
})

test('竖排、从右向左排版和跨栏锚点', () => {
  const el = surface('vertical-rl')
  const pages = measureColumns(el)
  assert.equal(pages.count, 5)
  pages.write(2)
  assert.equal(el.scrollTop, 1120)
  assert.equal(el.scrollLeft, 0)
  assert.equal(pages.read(), 2)
  assert.equal(pages.locate({ getClientRects: () => [{ top: 580 }, { top: 1140 }] }), 3)
  const rtl = surface('horizontal-tb', 'rtl')
  const reversed = measureColumns(rtl)
  reversed.write(2)
  assert.equal(rtl.scrollLeft, -681)
  assert.equal(reversed.read(), 2)
  assert.equal(reversed.locate({ getClientRects: () => [{ right: 693 }] }), 1)
})
