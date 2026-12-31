import assert from 'node:assert/strict'
import test from 'node:test'
import { planTitle } from '../src/lib/headings.ts'

const p = (x, a) => ({ t: 'p', x, a })
const title = '第三章 海潮'
const book = '海边'
const body = p('夜色安静，远处传来海浪声。', 'body')

test('原书有语义标题时，无论目录怎样命名均只保留原题', () => {
  for (const t of ['h1', 'h2', 'h3', 'h4', 'h5', 'h6']) {
    const blocks = [{ t, x: '潮声', a: 'start' }, body]
    assert.deepEqual(planTitle(blocks, title, book, true), { heading: '潮声', lead: 0, supplement: '' })
  }
})

test('普通段落中的章名、全角空白、缺章号及换行均原位展示', () => {
  for (const x of ['第三章　海潮', '海潮', '第三章：海潮', '第三章\n海潮', '第三章']) {
    assert.deepEqual(planTitle([p(x), body], title, book, true), { heading: x, lead: 0, supplement: '' })
  }
  assert.equal(planTitle([p('Ｃｈａｐｔｅｒ　１'), body], 'Chapter 1', book, true).lead, 0)
})

test('只补缺失标题，沿用原章名，不把书名或占位标题写入正文', () => {
  assert.equal(planTitle([body], title, book, true).supplement, title)
  for (const name of [book, '', '  ', 'x'.repeat(121)]) {
    assert.equal(planTitle([body], name, book, true).supplement, '')
  }
  assert.equal(planTitle([body], title, book, false).supplement, '')
  assert.equal(planTitle([p('海潮'), body], title, book, false).lead, -1)
})

test('只在句中出现标题片段不能认成标题，重复句和已有锚点保持不变', () => {
  const blocks = Object.freeze([
    Object.freeze(p('雨落在林间', 'one')),
    Object.freeze(p('雨落在林间', 'two')),
    body,
  ])
  const before = structuredClone(blocks)
  assert.deepEqual(planTitle(blocks, '雨落在林间的时光', book, true), {
    heading: '',
    lead: -1,
    supplement: '雨落在林间的时光',
  })
  assert.deepEqual(blocks, before)
})

test('章中小节和只有章中锚点的目录名不会移到章首', () => {
  const blocks = [body, p('月亮升起来了。'), p('潮水涨起来了。'), { t: 'h2', x: '小节', a: 'section' }]
  assert.equal(planTitle(blocks, '小节', book, true).supplement, '')
  assert.equal(
    planTitle(blocks, '小节别名', book, true, [{ title: '小节别名', anchor: 'section' }]).supplement,
    '',
  )
  assert.equal(planTitle(blocks, title, book, true, [{ title, anchor: 'body' }]).supplement, title)
  assert.equal(blocks[3].a, 'section')
  assert.equal(blocks[0].a, 'body')
})

test('不向封面、空页、扉页、分段标题或带题记的标题页加标题', () => {
  const img = { t: 'img', x: '远山', src: 'cover.png' }
  for (const blocks of [
    [],
    [img],
    [img, body],
    [{ t: 'hr', x: '' }, body],
    [p('海'), p('潮'), body],
    [body, { t: 'h2', x: '风' }],
  ]) {
    assert.equal(planTitle(blocks, '海潮', book, true).supplement, '')
  }
})
