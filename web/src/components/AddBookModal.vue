<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useToast } from '../lib/toast'
const props = defineProps<{ initial?: 'browse' | 'scan' | 'path' }>()
function lastPath() {
  try {
    return localStorage.getItem('go-epub:lastdir') || ''
  } catch {
    return ''
  }
}
import { api, formatSize, type Book, type FsEntry, type FsListing } from '../lib/api'
import Segmented from './Segmented.vue'
import AppButton from './AppButton.vue'
import AppModal from './AppModal.vue'
import AppSwitch from './AppSwitch.vue'

const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ added: [Book]; refresh: [] }>()
const toast = useToast()

const tab = ref<'browse' | 'path' | 'scan'>('browse')
const listing = ref<FsListing | null>(null)
const loading = ref(false)
const errMsg = ref('')
const adding = ref('')
const addedCount = ref(0)

const manualPath = ref('')
const scanDir = ref('')
const recursive = ref(true)
const scanning = ref(false)
const scanResult = ref<{
  added: number
  existed: number
  failed: string[]
  found: number
  truncated: boolean
} | null>(null)

const tabs = [
  { label: '浏览目录', value: 'browse', icon: 'i-lucide-folder-open' },
  { label: '输入路径', value: 'path', icon: 'i-lucide-corner-down-right' },
  { label: '批量扫描', value: 'scan', icon: 'i-lucide-scan-text' },
]

const crumbs = computed(() => {
  const p = listing.value?.path || ''
  if (!p) return []
  const sep = p.includes('\\') ? '\\' : '/'
  const parts = p.split(sep).filter(Boolean)
  const out: { name: string; path: string }[] = []
  let acc = ''
  for (let i = 0; i < parts.length; i++) {
    acc = sep === '/' ? `${acc}/${parts[i]}` : `${acc}${parts[i]}\\`
    out.push({ name: parts[i], path: acc })
  }
  return out
})

async function loadPath(p: string) {
  loading.value = true
  errMsg.value = ''
  try {
    listing.value = await api.listFS(p)
    try {
      localStorage.setItem('go-epub:lastdir', listing.value.path)
    } catch {
      /* private mode */
    }
  } catch (e) {
    errMsg.value = e instanceof Error ? e.message : String(e)
  } finally {
    loading.value = false
  }
}

function openDir(entry: FsEntry) {
  loadPath(entry.path)
}

async function addPath(path: string) {
  if (adding.value) return
  adding.value = path
  try {
    const res = await api.addBook(path)
    if (!res.existed) addedCount.value++
    toast.add({
      title: res.existed ? '已在书架中' : '已加入书架',
      description: res.book.title,
      color: res.existed ? 'neutral' : 'success',
      icon: res.existed ? 'i-lucide-info' : 'i-lucide-circle-check',
    })
    emit('added', res.book)
  } catch (e) {
    toast.add({
      title: '添加失败',
      description: e instanceof Error ? e.message : String(e),
      color: 'error',
      icon: 'i-lucide-circle-alert',
    })
  } finally {
    adding.value = ''
  }
}

async function submitManual() {
  if (!manualPath.value.trim()) return
  await addPath(manualPath.value.trim())
}

async function runScan() {
  if (!scanDir.value.trim() || scanning.value) return
  scanning.value = true
  scanResult.value = null
  try {
    const res = await api.scanDir(scanDir.value.trim(), recursive.value)
    scanResult.value = res
    emit('refresh')
    toast.add({
      title: res.truncated ? '已达到单次扫描上限' : '扫描完成',
      description: `发现 ${res.found} 本，新增 ${res.added} 本，已存在 ${res.existed} 本`,
      color: res.truncated || res.failed.length ? 'warning' : 'success',
      icon: 'i-lucide-circle-check',
    })
  } catch (e) {
    toast.add({
      title: '扫描失败',
      description: e instanceof Error ? e.message : String(e),
      color: 'error',
      icon: 'i-lucide-circle-alert',
    })
  } finally {
    scanning.value = false
  }
}

watch(open, (v) => {
  if (!v) return
  tab.value = props.initial || 'browse'
  addedCount.value = 0
  scanResult.value = null
  if (tab.value === 'browse' && !listing.value) {
    loadPath(lastPath())
  }
  if (tab.value === 'scan' && !scanDir.value) {
    scanDir.value = listing.value?.path || lastPath()
  } else if (tab.value === 'scan' && listing.value?.path) {
    scanDir.value = listing.value.path
  }
})

watch(tab, (v) => {
  if (v === 'browse' && !listing.value && !loading.value) loadPath(lastPath())
  if (v === 'scan' && !scanDir.value && listing.value?.path) scanDir.value = listing.value.path
})
</script>

<template>
  <AppModal v-model:open="open" width="max-w-[760px]">
    <div class="sheet-head">
      <div class="min-w-0">
        <h2 id="sheet-title" class="sheet-title">添加 EPUB 图书</h2>
        <p class="sheet-desc">
          在本机或服务器选择文件，<span class="text-[var(--app-ink-2)]">不会复制或移动你的 EPUB 文件</span>
        </p>
      </div>
      <button
        type="button"
        class="ctl ctl-ghost ctl-sm ctl-square -mt-0.5 -mr-1"
        aria-label="关闭"
        @click="open = false"
      >
        <UIcon name="i-lucide-x" class="size-3.5" />
      </button>
    </div>

    <div class="px-5 pt-4">
      <Segmented v-model="tab" :options="tabs" />
    </div>

    <!-- 浏览目录 -->
    <div v-if="tab === 'browse'" class="px-5 pt-3.5 pb-5">
      <div
        class="flex items-center gap-1.5 rounded-[var(--radius-md)] border border-[var(--app-line)] bg-[var(--app-surface-2)] p-1"
      >
        <AppButton
          variant="ghost"
          size="sm"
          square
          icon="i-lucide-arrow-up"
          title="上级目录"
          :disabled="!listing?.parent"
          @click="listing?.parent && loadPath(listing.parent)"
        />
        <div class="scroll-slim flex flex-1 items-center gap-0.5 overflow-x-auto whitespace-nowrap">
          <button
            v-for="c in crumbs"
            :key="c.path"
            class="cursor-pointer rounded-[var(--radius-xs)] px-1.5 py-0.5 text-[12px] text-[var(--app-muted)] transition hover:bg-[var(--c-hover)] hover:text-[var(--app-ink)]"
            @click="loadPath(c.path)"
          >
            {{ c.name }}
          </button>
        </div>
        <AppButton
          variant="ghost"
          size="sm"
          square
          icon="i-lucide-refresh-cw"
          title="刷新"
          :loading="loading"
          @click="loadPath(listing?.path || '')"
        />
      </div>

      <div v-if="listing?.roots?.length" class="mt-2 flex flex-wrap gap-1.5">
        <button v-for="r in listing?.roots || []" :key="r.path" class="chip" @click="loadPath(r.path)">
          <UIcon name="i-lucide-hard-drive" class="size-3" />
          {{ r.name }}
        </button>
      </div>

      <div
        class="scroll-slim mt-3 h-[318px] overflow-y-auto rounded-[var(--radius-md)] border border-[var(--app-line)]"
      >
        <div
          v-if="loading"
          class="flex h-full items-center justify-center gap-2 text-[12px] text-[var(--app-subtle)]"
        >
          <UIcon name="i-lucide-loader-circle" class="spin-slow size-4" />
          正在读取目录…
        </div>
        <div v-else-if="errMsg" class="p-6 text-center text-[13px] text-[var(--c-danger)]">{{ errMsg }}</div>
        <div v-else-if="!listing?.entries?.length" class="p-10 text-center text-[13px] text-[var(--app-subtle)]">
          此目录下没有子目录或 EPUB 文件
        </div>
        <template v-else>
          <button
            v-for="e in listing.entries"
            :key="e.path"
            type="button"
            class="group flex w-full cursor-pointer items-center gap-2.5 border-b border-[var(--app-line)]/60 px-3 py-2 text-left last:border-0 transition-colors hover:bg-[var(--app-accent-soft)]"
            @click="e.isDir ? openDir(e) : addPath(e.path)"
          >
            <UIcon
              :name="e.isDir ? 'i-lucide-folder' : 'i-lucide-book'"
              class="size-4 shrink-0"
              :class="e.isDir ? 'text-amber-600/80' : 'text-[var(--app-accent)]'"
            />
            <span
              class="min-w-0 flex-1 truncate text-[13px]"
              :class="e.isDir ? 'text-[var(--app-ink)]' : 'text-[var(--app-ink-2)]'"
            >
              {{ e.name }}
            </span>
            <span v-if="!e.isDir" class="mono-num shrink-0 text-[11px] text-[var(--app-subtle)]">
              {{ formatSize(e.size) }}
            </span>
            <span
              class="shrink-0 text-[11px] transition"
              :class="
                e.isDir
                  ? 'text-[var(--app-faint)] group-hover:text-[var(--app-muted)]'
                  : 'text-[var(--app-accent)] opacity-0 group-hover:opacity-100'
              "
            >
              <UIcon v-if="adding === e.path" name="i-lucide-loader-circle" class="spin-slow size-3.5" />
              <template v-else>{{ e.isDir ? '' : '添加' }}</template>
            </span>
          </button>
        </template>
      </div>
      <p class="mt-2 text-[11px] leading-relaxed text-[var(--app-subtle)]">
        点击 EPUB 即可添加，支持连续添加多本。
      </p>
    </div>

    <!-- 手动输入 -->
    <div v-else-if="tab === 'path'" class="px-5 pt-4 pb-6">
      <label class="mb-2 block text-[12px] text-[var(--app-muted)]">EPUB 文件的完整路径</label>
      <div class="flex gap-2">
        <div class="input flex-1">
          <UIcon name="i-lucide-file-text" class="size-3.5 shrink-0 text-[var(--app-subtle)]" />
          <input
            v-model="manualPath"
            placeholder="例如 /home/me/books/三体.epub 或 D:\Books\三体.epub"
            @keyup.enter="submitManual"
          />
        </div>
        <AppButton variant="primary" :loading="!!adding" @click="submitManual">添加</AppButton>
      </div>
      <p class="mt-2.5 text-[11px] leading-relaxed text-[var(--app-subtle)]">
        支持绝对路径，也可用
        <code class="rounded-[var(--radius-xs)] bg-[var(--c-hover)] px-1 py-0.5">~/</code> 表示用户主目录。
        服务只保存路径与解析出的书籍信息，原文件保持不动。
      </p>
    </div>

    <!-- 批量扫描 -->
    <div v-else class="px-5 pt-4 pb-6">
      <label class="mb-2 block text-[12px] text-[var(--app-muted)]">扫描目录</label>
      <div class="flex gap-2">
        <div class="input flex-1">
          <UIcon name="i-lucide-folder-search" class="size-3.5 shrink-0 text-[var(--app-subtle)]" />
          <input v-model="scanDir" placeholder="例如 D:\Books" @keyup.enter="runScan" />
        </div>
        <AppButton variant="primary" icon="i-lucide-scan-text" :loading="scanning" @click="runScan">
          开始扫描
        </AppButton>
      </div>
      <div
        class="mt-3 flex items-center justify-between rounded-[var(--radius-md)] bg-[var(--app-surface-2)] px-3.5 py-2.5"
      >
        <div>
          <div class="text-[13px] text-[var(--app-ink-2)]">包含子目录</div>
          <div class="mt-0.5 text-[11px] text-[var(--app-subtle)]">递归查找最多 6 层子目录中的 EPUB</div>
        </div>
        <AppSwitch v-model="recursive" label="包含子目录" />
      </div>

      <p v-if="scanResult?.truncated" class="mt-3 text-xs text-amber-800">
        本次仅处理前 2,000 本，请按子目录继续扫描。
      </p>
      <div v-if="scanResult" class="mt-4 rounded-[var(--radius-md)] border border-[var(--app-line)] p-4">
        <div class="grid grid-cols-3 gap-3 text-center">
          <div>
            <div class="mono-num text-[20px] leading-tight text-[var(--app-ink)]">{{ scanResult.found }}</div>
            <div class="mt-0.5 text-[11px] text-[var(--app-subtle)]">发现</div>
          </div>
          <div>
            <div class="mono-num text-[20px] leading-tight text-[#4d7c0f]">{{ scanResult.added }}</div>
            <div class="mt-0.5 text-[11px] text-[var(--app-subtle)]">新增</div>
          </div>
          <div>
            <div class="mono-num text-[20px] leading-tight text-[var(--app-muted)]">{{ scanResult.existed }}</div>
            <div class="mt-0.5 text-[11px] text-[var(--app-subtle)]">已存在</div>
          </div>
        </div>
        <ul
          v-if="scanResult.failed.length"
          class="scroll-slim mt-3 max-h-24 space-y-1 overflow-y-auto border-t border-[var(--app-line)] pt-2"
        >
          <li v-for="(f, i) in scanResult.failed" :key="i" class="text-[11px] text-[var(--c-danger)]">
            · {{ f }}
          </li>
        </ul>
      </div>
      <p class="mt-3 text-[11px] leading-relaxed text-[var(--app-subtle)]">
        每次最多扫描 2,000 本。已有图书按路径去重，原文件保持不变。
      </p>
    </div>

    <div
      v-if="addedCount > 0"
      class="flex items-center justify-between border-t border-[var(--app-line)] bg-[var(--app-accent-soft)] px-5 py-2.5"
    >
      <span class="flex items-center gap-1.5 text-[12px] text-[var(--app-accent)]">
        <UIcon name="i-lucide-circle-check" class="size-3.5" />
        本次已添加 {{ addedCount }} 本
      </span>
      <AppButton size="sm" variant="default" @click="open = false">完成</AppButton>
    </div>
  </AppModal>
</template>
