// 只打包用得到的 Lucide 图标，避免整包 1900+ 图标进入产物（离线可用、体积可控）
import fs from 'node:fs'
import { createRequire } from 'node:module'
const require = createRequire(import.meta.url)
const src = require('@iconify-json/lucide/icons.json')

const names = [
  'library', 'library-big', 'book-open', 'book-marked', 'book-mark', 'book-copy', 'book',
  'settings', 'settings-2', 'sliders-horizontal', 'plus', 'minus', 'folder', 'folder-open',
  'folder-search', 'file-text', 'file-search', 'bookmark', 'bookmark-plus', 'list', 'list-tree',
  'list-ordered', 'chevron-left', 'chevron-right', 'chevron-down', 'chevron-up', 'chevrons-left',
  'chevrons-right', 'arrow-left', 'arrow-right', 'arrow-up', 'x', 'search', 'trash-2', 'refresh-cw',
  'rotate-ccw', 'maximize-2', 'minimize-2', 'sun', 'moon', 'type', 'align-left', 'align-justify',
  'check', 'circle-check', 'circle-alert', 'info', 'triangle-alert', 'ellipsis', 'panel-left',
  'panel-left-close', 'panel-left-open', 'palette', 'coffee', 'home', 'clock', 'hard-drive',
  'sparkles', 'corner-down-right', 'sun-medium', 'text-cursor', 'scan-text', 'rows-3', 'move-horizontal',
  'timer', 'loader-circle', 'circle-x', 'keyboard', 'eye', 'expand', 'shrink', 'gauge',
  'trash', 'square-check', 'square-check-big', 'square', 'arrow-up-down', 'layers', 'filter', 'tags',
]

const icons = {}
for (const n of names) {
  if (src.icons[n]) icons[n] = src.icons[n]
}
const out = { prefix: 'lucide', width: src.width ?? 24, height: src.height ?? 24, icons }
fs.writeFileSync(new URL('../src/icons.json', import.meta.url), JSON.stringify(out))
console.log('icons:', Object.keys(icons).length, 'missing:', names.filter(n => !src.icons[n]).join(','))
