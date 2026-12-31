import assert from 'node:assert/strict'
import test from 'node:test'
import { fontStack } from '../src/lib/fontStack.ts'

const fallback = 'var(--epub-user-font)'
test('书中指定字体优先，设置字体在通用字体之前', () => {
  assert.equal(fontStack('"书内宋体", Local, serif'), `"书内宋体", Local, ${fallback}, serif`)
  assert.equal(fontStack('Custom'), `Custom, ${fallback}`)
  assert.equal(fontStack('sans-serif'), `${fallback}, sans-serif`)
  assert.equal(fontStack('"serif"'), `"serif", ${fallback}`)
})
test('保留带逗号的字体名、转义、CSS 变量和引号', () => {
  for (const name of ['"Kai, Book"', "'+,x'", 'Text\\,One', 'var(--body, "A, B")']) {
    assert.equal(fontStack(`${name}, serif`), `${name}, ${fallback}, serif`)
  }
})
test('继承与重置不产生无效的 CSS，多次调用不重复注入', () => {
  for (const name of ['', 'inherit', 'unset']) assert.equal(fontStack(name), name)
  for (const name of ['initial', 'revert', 'revert-layer']) assert.equal(fontStack(name), fallback)
  const once = fontStack('Header, serif')
  assert.equal(fontStack(once), once)
})
