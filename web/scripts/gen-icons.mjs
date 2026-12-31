import fs from 'node:fs'
import { createRequire } from 'node:module'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const src = createRequire(import.meta.url)('@iconify-json/lucide/icons.json')
const dir = fileURLToPath(new URL('../src', import.meta.url))
const names = new Set()
for (const file of fs.readdirSync(dir, { recursive: true })) {
  if (!/\.(vue|ts)$/.test(file)) continue
  const text = fs.readFileSync(path.join(dir, file), 'utf8')
  for (const [, name] of text.matchAll(/i-lucide-([a-z0-9-]+)/g)) names.add(name)
}
const icons = {}
for (const name of [...names].sort()) {
  const icon = src.icons[name] || src.icons[src.aliases?.[name]?.parent]
  if (!icon) throw new Error('Unknown Lucide icon: ' + name)
  icons[name] = { body: icon.body }
}
fs.writeFileSync(path.join(dir, 'icons.json'), JSON.stringify({ icons }) + '\n')
