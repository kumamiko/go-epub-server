<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useToast } from '../lib/toast'
import { api } from '../lib/api'
import {
  exportSettingsJSON,
  importSettingsJSON,
  settings,
  storageAvailable,
} from '../lib/settings'
import { fontOf, readerVars } from '../lib/theme'
import TypographyPanel from '../components/TypographyPanel.vue'
import AppButton from '../components/AppButton.vue'

const router = useRouter()
const toast = useToast()
const meta = ref<Record<string, unknown> | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)

const cssVars = computed(() => readerVars(settings))

const sample = [
  { t: 'p', x: '风从窗缝里挤进来，掀动案上那册旧书的一角。书页翻过去，又翻回来，像是有人在低声念着一段无人知晓的往事。' },
  { t: 'p', x: '他把灯芯剪短了些，光便收拢在桌面上，只照亮手边两三尺的地方。远处是模糊的，书架、椅背、墙上的旧画，都退进暗处，只剩轮廓。这样的时刻适合读书——安静、缓慢、不被任何事情催促。' },
  { t: 'p', x: '“你还在等谁吗？”她问。' },
  { t: 'quote', x: '“不等谁了。”他说，“只是想让这一页多停留一会儿。”' },
  { t: 'p', x: '窗外的雨声密起来，落在瓦上，落在石阶上，落在多年以前的某个夜晚。他翻过下一页，字迹在灯下显得格外清楚，仿佛这些话是专为此刻写下的。' },
]

onMounted(async () => {
  try {
    meta.value = await api.meta()
  } catch {
    /* ignore */
  }
})

function back() {
  if (window.history.length > 1) router.back()
  else router.push('/')
}

function exportSettings() {
  const blob = new Blob([exportSettingsJSON()], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = 'go-epub-settings.json'
  a.click()
  URL.revokeObjectURL(url)
  toast.add({ title: '已导出设置', icon: 'i-lucide-circle-check' })
}

async function onImportFile(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  const text = await file.text()
  const res = importSettingsJSON(text)
  toast.add(
    res.ok
      ? { title: '已导入设置', description: '排版已按文件更新', icon: 'i-lucide-circle-check' }
      : { title: '导入失败', description: res.error, color: 'error', icon: 'i-lucide-circle-alert' },
  )
}
</script>

<template>
  <div class="min-h-dvh bg-[var(--app-bg)]">
    <header
      class="sticky top-0 z-30 border-b border-[var(--app-line)] bg-[var(--app-bg)]/85 backdrop-blur-xl"
    >
      <div class="mx-auto flex h-[60px] max-w-[1240px] items-center gap-2 px-4 sm:px-6">
        <AppButton
          variant="ghost"
          size="sm"
          square
          icon="i-lucide-arrow-left"
          title="返回"
          @click="back"
        />
        <div class="ml-1 min-w-0">
          <h1 class="text-[14px] font-semibold tracking-tight text-[var(--app-ink)]">阅读设置</h1>
          <p class="mt-0.5 truncate text-[11px] text-[var(--app-subtle)]">
            字体、背景、间距与版心，实时预览，改动即时保存在本浏览器
          </p>
        </div>
        <div class="ml-auto flex items-center gap-1.5">
          <AppButton variant="default" size="sm" icon="i-lucide-library" @click="router.push('/')">
            书架
          </AppButton>
        </div>
      </div>
    </header>

    <main class="mx-auto max-w-[1240px] px-4 py-7 sm:px-6">
      <div class="grid gap-6 lg:grid-cols-[1fr_400px]">
        <!-- 预览 -->
        <div class="lg:sticky lg:top-[84px] lg:self-start">
          <div class="mb-2 flex items-center justify-between gap-3">
            <span class="eyebrow">实时预览</span>
            <span class="mono-num text-[11px] text-[var(--app-subtle)]">
              {{ fontOf(settings.fontFamily).name }} · {{ settings.fontSize }}px ·
              {{ settings.lineHeight.toFixed(2) }} 倍
            </span>
          </div>
          <div
            class="reader-page relative max-h-[420px] overflow-hidden sm:max-h-[560px] rounded-[var(--radius-card)] ring-1 ring-black/5 shadow-[0_20px_50px_-30px_rgba(27,26,23,0.6)]"
            :style="cssVars"
          >
            <div class="reader-inner">
              <div class="reader-chapter-title">第三章 · 灯下</div>
              <div class="reader-body">
                <div v-for="(b, i) in sample" :key="i" class="blk" :class="'blk-' + b.t">{{ b.x }}</div>
              </div>
              <div class="h-10" />
            </div>
            <!-- 预览底部渐隐：说明这是"取景框"，比硬切更自然 -->
            <div
              class="pointer-events-none absolute inset-x-0 bottom-0 h-16"
              style="background: linear-gradient(to bottom, transparent, var(--r-bg))"
            />
          </div>
          <p class="mt-2 text-center text-[11px] text-[var(--app-subtle)]">
            预览使用与阅读界面完全相同的排版样式
          </p>
        </div>

        <!-- 控制面板 -->
        <div class="space-y-3.5">
          <div class="panel px-4 py-3.5">
            <TypographyPanel />
          </div>

          <div class="panel px-4 py-4">
            <div class="eyebrow mb-3 flex items-center gap-1.5">
              <UIcon name="i-lucide-hard-drive" class="size-3.5" />
              数据与存储
            </div>
            <dl class="space-y-2 text-[12px]">
              <div class="flex gap-3">
                <dt class="w-16 shrink-0 text-[var(--app-subtle)]">数据目录</dt>
                <dd class="min-w-0 flex-1 truncate font-mono text-[11px] text-[var(--app-ink-2)]">
                  {{ meta?.dataDir || '—' }}
                </dd>
              </div>
              <div class="flex gap-3">
                <dt class="w-16 shrink-0 text-[var(--app-subtle)]">数据库</dt>
                <dd class="min-w-0 flex-1 truncate font-mono text-[11px] text-[var(--app-ink-2)]">
                  {{ meta?.dbPath || '—' }}
                </dd>
              </div>
              <div class="flex gap-3">
                <dt class="w-16 shrink-0 text-[var(--app-subtle)]">排版设置</dt>
                <dd class="min-w-0 flex-1 text-[11px] text-[var(--app-ink-2)]">
                  {{ storageAvailable ? '本浏览器 localStorage（不跨设备）' : '内存态（浏览器禁用了存储）' }}
                </dd>
              </div>
              <div class="flex gap-3">
                <dt class="w-16 shrink-0 text-[var(--app-subtle)]">运行内存</dt>
                <dd class="min-w-0 flex-1 font-mono text-[11px] text-[var(--app-ink-2)]">
                  {{ (meta?.memory as any)?.heapAllocMB?.toFixed(1) || '—' }} MB 堆内存 ·
                  {{ (meta?.memory as any)?.goroutines || '—' }} goroutine
                </dd>
              </div>
            </dl>
            <div class="mt-3 flex items-center gap-1.5 border-t border-[var(--app-line)] pt-3">
              <AppButton
                size="sm"
                icon="i-lucide-arrow-up"
                @click="exportSettings"
              >
                导出设置
              </AppButton>
              <AppButton
                size="sm"
                icon="i-lucide-file-text"
                @click="fileInput?.click()"
              >
                导入设置
              </AppButton>
              <input
                ref="fileInput"
                type="file"
                accept="application/json,.json"
                class="hidden"
                @change="onImportFile"
              />
              <span class="ml-auto text-[10px] leading-tight text-[var(--app-faint)]">换设备前可先导出</span>
            </div>
          </div>

          <div class="panel px-4 py-3.5">
            <div class="flex items-center gap-1.5 text-[12px] text-[var(--app-ink-2)]">
              <UIcon name="i-lucide-info" class="size-3.5 text-[var(--app-subtle)]" />
              go-epub <span v-if="meta?.version">v{{ meta.version }}</span>
            </div>
            <p class="mt-1.5 text-[11px] leading-relaxed text-[var(--app-subtle)]">
              图书保留在原路径。阅读进度和书签保存在书库，排版设置保存在此浏览器，可导出或导入。
              在阅读器中可为每本书单独切换排版模式。原书模式会把这里选择的字体作为备用字体。
            </p>
          </div>
        </div>
      </div>
    </main>
  </div>
</template>
